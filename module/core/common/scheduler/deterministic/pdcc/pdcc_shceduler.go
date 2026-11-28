/*
Copyright (C) BABEC. All rights reserved.

SPDX-License-Identifier: Apache-2.0
*/
package pdcc

import (
	"sync"
	"time"

	"chainmaker.org/chainmaker/logger/v2"
	commonPb "chainmaker.org/chainmaker/pb-go/v2/common"
	"chainmaker.org/chainmaker/protocol/v2"

	"chainmaker.org/chainmaker-go/module/core/common/scheduler/deterministic"
	"chainmaker.org/chainmaker-go/module/core/provider/conf"
)

const (
	// batchSize 动态调整参数（按“本次区块”的表现来调“下一个区块”的 batchSize）
	// 说明：只有当本次区块 tx 数足够大时，差值才具有代表性；否则跳过调整以避免抖动。
	batchAdjustMinTxCount = 990
	HighBatchSize         = 320
	LowBatchSize          = 32

	batchAdjustHighToLowDiff = 13
	batchAdjustLowToHighDiff = 5
)

// txExecInfo 存储交易执行的相关信息
type txExecInfo struct {
	tx           *commonPb.Transaction
	txSimContext protocol.TxSimContext
	txRWSet      *commonPb.TxRWSet

	//originalIndex         int // 原始索引，用于确定性排序
	//rwSetCount            int // 读写集总数量，用于重排序
}

// PDCCScheduler A deterministic parallel scheduler
type PDCCScheduler struct {
	lock        sync.Mutex
	log         protocol.Logger
	chainConf   protocol.ChainConf
	storeHelper conf.StoreHelper
	vmHelper    *deterministic.CommonVMHelper // Shared VM execution helper
	txRWSetMap  map[string]*commonPb.TxRWSet  // key: string(txId), value: *commonPb.TxRWSet  todo chainmaker的这个也要改
	batchSize   int                           // 批处理大小，从配置文件读取或使用默认值

	batchSizeFixed bool // batchSize是否由配置文件固定；固定后不再触发adjustBatchSize动态调整

	highBatchSize int // 高并发 batchSize
	lowBatchSize  int // 低并发 batchSize

	// enableReValidation 控制是否开启 phase5 Re-validation（挽救冲突依赖已全部abort的交易）。
	// 由链配置 scheduler.disable_re_validation_for_pdcc 控制：false（默认）开启，true 跳过。
	enableReValidation bool
}

// NewPDCCScheduler creates a new PDCC transaction scheduler
func NewPDCCScheduler(vmMgr protocol.VmManager, chainConf protocol.ChainConf, storeHelper conf.StoreHelper, ac protocol.AccessControlProvider) protocol.TxScheduler {
	log := logger.GetLoggerByChain(logger.MODULE_CORE, chainConf.ChainConfig().ChainId)
	log.Infof("[scheduler] use the deterministic PDCC scheduler")

	batchSize := 0
	batchSizeFixed := false

	// 从配置文件读取 batch_size：
	// 若已配置（>0），则PDCC的batchSize恒定为该配置值，不再触发adjustBatchSize动态调整；
	// 若未配置（=0）则使用默认值（CPU核心数 * 10），并按区块表现动态调整。
	configBatchSize := int(chainConf.ChainConfig().Scheduler.GetBatchSize())

	if configBatchSize > 0 {
		batchSize = configBatchSize
		batchSizeFixed = true
		log.Infof("PDCC batchSize configured from chain config: %d (fixed, dynamic adjustment disabled)", batchSize)
	} else {
		batchSize = HighBatchSize //comment:启动时默认的batchSize
		log.Infof("PDCC batchSize not configured, using default value: %d",
			batchSize)
	}

	disableReValidation := chainConf.ChainConfig().Scheduler.GetDisableReValidationForPdcc()
	log.Infof("PDCC disable_re_validation_for_pdcc=%v, phase5 re-validation enabled=%v",
		disableReValidation, !disableReValidation)

	scheduler := &PDCCScheduler{
		log:                log,
		chainConf:          chainConf,
		storeHelper:        storeHelper,
		batchSize:          batchSize,
		batchSizeFixed:     batchSizeFixed,
		highBatchSize:      HighBatchSize,
		lowBatchSize:       LowBatchSize,
		enableReValidation: !disableReValidation,
	}

	scheduler.vmHelper = deterministic.NewCommonVMHelper(log, chainConf, vmMgr, ac)

	return scheduler
}

// 说明：v2.3.5之后，交易执行时，如果从自己的写集中读取，那么这个读集不会被记录到最终txSimContext中的读集中

// Schedule schedules the transactions using PDCC algorithm.
func (ps *PDCCScheduler) Schedule(block *commonPb.Block, txBatch []*commonPb.Transaction, snapshot protocol.Snapshot) (map[string]*commonPb.TxRWSet, map[string][]*commonPb.ContractEvent, error) {
	ps.lock.Lock()
	defer ps.lock.Unlock()
	defer ps.vmHelper.ReleaseContractCache()
	ps.log.Infof("PDCC schedule start, block_number = %v, tx_count = %d, batchsize = %d", block.Header.BlockHeight, len(txBatch), ps.batchSize)

	ps.txRWSetMap = make(map[string]*commonPb.TxRWSet, len(txBatch))
	block.Txs = make([]*commonPb.Transaction, 0, len(txBatch))

	// 循环调度，直到 txBatch 为空
	startTime := time.Now()
	roundNum := 0
	var (
		phase1Time, phase2Time, phase3Time, phase4Time time.Duration
		phase5Time, phase6Time, phase7Time             time.Duration
	)
	var totalCommitRate float64

	for len(txBatch) > 0 {
		roundNum++

		//1. Deterministic Selection：依据BatchSize从当前txBatch中选取前BatchSize个序号最小交易进行调度，txBatch为剩余交易池
		t := time.Now()
		batchSize := ps.batchSize
		if batchSize > len(txBatch) {
			batchSize = len(txBatch)
		}
		selectedTxs := make([]*commonPb.Transaction, batchSize)
		copy(selectedTxs, txBatch[:batchSize]) // copy后，selectedTxs是新的底层数组
		txBatch = txBatch[batchSize:]
		phase1Time += time.Since(t)

		// 2. Execution：将selectedTxs并发地在当前相同的snapshot上执行。
		t = time.Now()
		var wg sync.WaitGroup
		execInfos := make([]txExecInfo, batchSize)
		for i, tx := range selectedTxs {
			wg.Add(1)
			go func(idx int, transaction *commonPb.Transaction) {
				defer wg.Done()

				txSimContext, _, runTxSuccess := ps.vmHelper.ExecuteTx(transaction, snapshot, block)
				txRWSet := txSimContext.GetTxRWSet(runTxSuccess)
				fillStateKeys(txRWSet) // 执行后为读写集回填 StateKey，供后续热点路径直接复用，避免重复拼接分配

				execInfos[idx] = txExecInfo{
					tx:           transaction,
					txSimContext: txSimContext,
					txRWSet:      txRWSet,

					//originalIndex: idx,
					//rwSetCount:    len(txRWSet.TxReads) + len(txRWSet.TxWrites),
				}
			}(i, tx)
		}
		wg.Wait()
		phase2Time += time.Since(t)

		// 3.Write-Set Merging：将每笔交易的写集WS(TXi)进行合并，生成写集多版本总表MasterWS。
		t = time.Now()
		type MasterWriteSet map[string][]int // string：stateKey = contractName + string(key) todo：后续考虑是否预分配
		masterWS := make(MasterWriteSet)

		// 直接按序合并，一笔交易对同一个key只有一个写入.
		for idx, execInfo := range execInfos {
			for _, w := range execInfo.txRWSet.TxWrites {
				masterWS[w.StateKey] = append(masterWS[w.StateKey], idx) // comment：注意这里是升序
			}
		}
		phase3Time += time.Since(t)

		// 4. Conflict Detection：依据MasterWS，对每笔交易的读集进行冲突检测，检测不通过则标记abort并记录冲突依赖。todo：这里先串行吧
		t = time.Now()
		// abort 标记：初始均为 false。 true 表示该交易需要被abort
		abortFlags := make([]bool, len(execInfos))
		// 冲突依赖记录：记录每个被abort交易依赖的前序交易索引列表, conflictDeps[i] 表示交易i被abort是因为依赖了哪些前序交易
		conflictDeps := make([][]int, len(execInfos))

		for txIndex, info := range execInfos {
			hasConflict, conflictingTxs := isRAWConflictWithDeps(txIndex, info.txRWSet.TxReads, masterWS)
			if hasConflict {
				abortFlags[txIndex] = true
				conflictDeps[txIndex] = conflictingTxs
			}
		}
		phase4Time += time.Since(t)

		//5. Re-validation：检查记录的冲突依赖前序交易是否都被abort了，如果是则挽救该交易；只要有一个前序交易没被abort，则继续abort。
		// 链配置 disable_re_validation_for_pdcc=true 时跳过本阶段（被abort的交易直接留待下一轮重试）。
		t = time.Now()
		if ps.enableReValidation {
			ps.rechecking(execInfos, abortFlags, conflictDeps)
		}
		phase5Time += time.Since(t)

		// 6. Commit：合并写集后一次性应用到 snapshot.writeTable
		t = time.Now()
		mergedWrites := make(map[string]*commonPb.TxWrite) // key -> 最终要应用的 TxWrite
		committedTxs := 0

		for txIndex, execInfo := range execInfos {
			if abortFlags[txIndex] {
				continue
			}

			committedTxs++ // comment：可以作为调度信息
			for _, w := range execInfo.txRWSet.TxWrites {
				// txIndex 按升序遍历，后覆盖即保留序号最大的写
				mergedWrites[w.StateKey] = w
			}
		}

		if len(mergedWrites) > 0 {
			writes := make([]*commonPb.TxWrite, 0, len(mergedWrites))
			for _, w := range mergedWrites {
				writes = append(writes, w) // comment:writes是无序的，it's ok cause it is 并发安全的写集。
			}
			snapshot.ApplyWritesToWriteTable(writes)
		}
		phase6Time += time.Since(t)

		// 7. Transaction Reset：将上一批中最终被abort的交易放回剩余交易池txBatch，从剩余交易池中选取前BatchSize个交易进行下一轮调度
		t = time.Now()
		abortedTxs := make([]*commonPb.Transaction, 0, batchSize-committedTxs)
		for i := range execInfos {
			if abortFlags[i] {
				abortedTxs = append(abortedTxs, execInfos[i].tx)
			} else {
				ps.txRWSetMap[execInfos[i].txRWSet.TxId] = execInfos[i].txRWSet
				execInfos[i].tx.Result = execInfos[i].txSimContext.GetTxResult()
				block.Txs = append(block.Txs, execInfos[i].tx) // comment：block.Txs的顺序即为可串行化顺序
			}
		}

		// 将被 abort 的交易放回 txBatch 头部（prepend）
		if len(abortedTxs) > 0 {
			txBatch = append(abortedTxs, txBatch...)
		}

		commitRate := float64(committedTxs) / float64(batchSize)
		totalCommitRate += commitRate
		phase7Time += time.Since(t)
	}

	// 以区块为单位进行batchsize动态调整；配置文件已固定batchSize时不再触发
	if !ps.batchSizeFixed {
		ps.adjustBatchSize(len(block.Txs), roundNum)
	}

	totalTime := time.Since(startTime)
	tps := float64(len(block.Txs)) / totalTime.Seconds()

	averageCommitRate := 0.0
	if roundNum > 0 {
		averageCommitRate = totalCommitRate / float64(roundNum)
	}

	ps.log.Infof("PDCC schedule completed after %d rounds, total time=%v, total txs=%d, TPS=%.2f, average commit rate=%.2f%%, blockheight=%d",
		roundNum, totalTime, len(block.Txs), tps, averageCommitRate*100, block.Header.BlockHeight)
	ps.log.Infof("PDCC phase time: phase1(selection)=%v phase2(execution)=%v phase3(merging)=%v phase4(conflictDetection)=%v phase5(revalidation)=%v phase6(commit)=%v phase7(txReset)=%v",
		phase1Time, phase2Time, phase3Time, phase4Time, phase5Time, phase6Time, phase7Time)

	return ps.txRWSetMap, nil, nil
}

// commit 阶段已直接合并写集并应用到 snapshot.writeTable，无需 snapshot cache

// SimulateWithDag simulates the execution of transactions using the DAG in the block.
func (ps *PDCCScheduler) SimulateWithDag(block *commonPb.Block, snapshot protocol.Snapshot) (map[string]*commonPb.TxRWSet, map[string]*commonPb.Result, error) {
	ps.lock.Lock()
	defer ps.lock.Unlock()
	defer ps.vmHelper.ReleaseContractCache()

	ps.log.Infof("PDCC simulate with DAG start, block_number = %v, tx_count = %d",
		block.Header.BlockHeight, len(block.Txs))

	// TODO: Implement DAG-based simulation
	// Use the DAG information from the block to execute transactions

	//txRwSetMap, txResultMap, err := ps.simulateWithDag(block, snapshot)

	//if err != nil {
	//	ps.log.Errorf("PDCC simulate with DAG failed: %v", err)
	//	return nil, nil, err
	//}
	//
	//ps.log.Infof("PDCC simulate with DAG finish, block_number = %v", block.Header.BlockHeight)

	return nil, nil, nil
}

// Halt stops the scheduler and releases resources
func (ps *PDCCScheduler) Halt() {
	// todo
}
