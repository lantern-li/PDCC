package pdcc

import (
	"fmt"

	commonPb "chainmaker.org/chainmaker/pb-go/v2/common"
)

func fillStateKeys(rwSet *commonPb.TxRWSet) {
	for _, r := range rwSet.TxReads {
		r.StateKey = stateKey(r.ContractName, r.Key)
	}
	for _, w := range rwSet.TxWrites {
		w.StateKey = stateKey(w.ContractName, w.Key)
	}
}

func stateKey(contractName string, key []byte) string {
	return contractName + string(key)
}

// adjustBatchSize 根据本次区块的实际回滚轮次动态调整 batchSize（用于下一个区块）。
func (ps *PDCCScheduler) adjustBatchSize(blockTxCount, actualRoundNum int) {

	// 用“本次区块”的数据来决定“下一个区块”用什么 batchSize
	if blockTxCount < batchAdjustMinTxCount {
		ps.log.DebugDynamic(func() string {
			return fmt.Sprintf("PDCC batchSize adjust skipped (txCount=%d, minTx=%d)", blockTxCount, batchAdjustMinTxCount)
		})
		return
	}

	baseRound := (blockTxCount + ps.batchSize - 1) / ps.batchSize // comment：向上取整

	diff := actualRoundNum - baseRound

	newBatchSize := ps.batchSize
	if ps.batchSize == ps.highBatchSize {
		if diff > batchAdjustHighToLowDiff {
			newBatchSize = ps.lowBatchSize
		}
	} else if ps.batchSize == ps.lowBatchSize {
		if diff < batchAdjustLowToHighDiff {
			newBatchSize = ps.highBatchSize
		}
	}

	if newBatchSize != ps.batchSize {
		ps.log.DebugDynamic(func() string {
			return fmt.Sprintf("PDCC batchSize adjusted: %d -> %d (txCount=%d, batchUsed=%d, rounds=%d, baseRounds=%d, diff=%d)",
				ps.batchSize, newBatchSize, blockTxCount, ps.batchSize, actualRoundNum, baseRound, diff)
		})
		ps.batchSize = newBatchSize
	}
}

// recheckTransaction 对单个被abort的交易进行再检查
func (ps *PDCCScheduler) recheckTransaction(conflictingTxs []int, abortFlags []bool) bool {
	// 检查所有冲突依赖的前序交易
	for _, conflictTxIdx := range conflictingTxs {
		if !abortFlags[conflictTxIdx] {
			// 前序交易没有被abort（即被提交了），当前交易无法被挽救
			return false
		}
	}

	// 所有产生RAW冲突的前序交易都被abort了，当前交易可以被挽救
	return true
}

// rechecking 串行检查被abort的交易，检查其记录的冲突依赖前序交易是否都被abort了，如果是则挽救该交易
func (ps *PDCCScheduler) rechecking(execInfos []txExecInfo, abortFlags []bool, conflictDeps [][]int) {
	for txIndex := range execInfos {
		if !abortFlags[txIndex] {
			// 该交易未被abort，跳过
			continue
		}

		// 检查该交易是否被"冤枉"了
		// 直接使用预先记录的冲突依赖，无需重新遍历读集
		isRescued := ps.recheckTransaction(conflictDeps[txIndex], abortFlags)

		if isRescued {
			// 交易被挽救，更新abort标记（写集应用延后到 rechecking 完成后统一执行）
			abortFlags[txIndex] = false
			ps.log.DebugDynamic(func() string {
				return fmt.Sprintf("Transaction %d rescued during rechecking, had %d conflicting dependencies (all aborted)", txIndex, len(conflictDeps[txIndex]))
			})
		} else {
			ps.log.DebugDynamic(func() string {
				return fmt.Sprintf("Transaction %d remains aborted, at least one of %d conflicting dependencies was committed", txIndex, len(conflictDeps[txIndex]))
			})
		}
	}
}

// isRAWConflictWithDeps 检查交易是否存在RAW冲突，并返回导致冲突的前序交易列表
// 参数：
//   - txIndex: 当前交易的索引
//   - readSet: 当前交易的读集
//   - masterWS: 写集多版本总表（key: stateKey, value: 写过该key的交易序号列表，升序）
//
// 返回：
//   - hasConflict: 是否存在RAW冲突
//   - conflictingTxs: 导致冲突的前序交易索引列表（如果无冲突则为空切片）
func isRAWConflictWithDeps(txIndex int, readSet []*commonPb.TxRead, masterWS map[string][]int) (bool, []int) {
	conflictingTxs := make([]int, 0)
	conflictMap := make(map[int]bool) // 用于去重

	for _, r := range readSet {
		writerIdxs, exists := masterWS[r.StateKey]
		if !exists {
			continue
		}

		// writerIdxs 已按交易序号升序
		// 找出所有序号小于当前交易的写操作（即前序交易）
		for _, writerIdx := range writerIdxs { // 这里从最小的序号开始找
			if writerIdx >= txIndex { // comment:理解这里的等于号
				break
			}

			// 找到一个产生RAW冲突的前序交易
			if !conflictMap[writerIdx] {
				conflictMap[writerIdx] = true
				conflictingTxs = append(conflictingTxs, writerIdx) // comment：注意这里要记录所有的冲突，后面rechecking要用。不能因为一个冲突就返回了。
			} // comment：这里的conflictingTxs是无序的
		}
	}

	return len(conflictingTxs) > 0, conflictingTxs
}
