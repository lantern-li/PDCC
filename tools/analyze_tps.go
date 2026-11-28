package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-echarts/go-echarts/v2/charts"
	"github.com/go-echarts/go-echarts/v2/components"
	"github.com/go-echarts/go-echarts/v2/opts"
)

// TPSData 存储解析出的TPS数据
type TPSData struct {
	BlockHeight int
	TotalTxs    int
	TPS         float64
}

// DagCostData 存储 CM-EXE DAG 构建耗时数据
type DagCostData struct {
	BlockHeight       int
	DagBuildingCostMs float64
}

// PdccMetadataData 存储 WRIA/PDCC phase10(roundCommitStats) 数据
type PdccMetadataData struct {
	BlockHeight            int
	RoundCommitStatsCostMs float64
}

// parsePdccLogFileTps 从日志文件中解析TPS数据（PDCC确定性调度器）
// 日志格式: PDCC schedule completed after X rounds, total time=XXms, total txs=XXX, TPS=XXX.XX, average commit rate=XX.XX%, blockheight=XXX
func parsePdccLogFileTps(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	// 正则表达式匹配: total time=XXms, total txs=XXX, TPS=XXX.XX, [average commit rate=XX.XX%,] blockheight=XXX
	// average commit rate 为新版 PDCC 调度器日志字段；保留可选匹配以兼容旧日志（及 BlockSTM 日志）。
	// total time 由 %v 打印 time.Duration，可能为 ns/µs/ms/s 中的任意单位。
	pattern := regexp.MustCompile(`total time=([\d.]+(?:ns|µs|ms|s)), total txs=(\d+), TPS=([\d.]+),(?: average commit rate=[\d.]+%,)? blockheight=(\d+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)

		if len(matches) == 5 {
			totalTxs, _ := strconv.Atoi(matches[2])
			tps, _ := strconv.ParseFloat(matches[3], 64)
			blockHeight, _ := strconv.Atoi(matches[4])

			data = append(data, TPSData{
				BlockHeight: blockHeight,
				TotalTxs:    totalTxs,
				TPS:         tps,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// parseOcc1LogFile 从日志文件中解析TPS数据（非确定性调度器）
// 日志格式: schedule tx batch finished, block 7461, success 1000, ... tps 23498.839498061967
func parseOcc1LogFile(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	// 正则表达式匹配: block XXXX, success XXX, ... tps XXXX.XXX
	pattern := regexp.MustCompile(`block (\d+), success (\d+),.*tps ([\d.]+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)

		if len(matches) == 4 {
			blockHeight, _ := strconv.Atoi(matches[1])
			totalTxs, _ := strconv.Atoi(matches[2])
			tps, _ := strconv.ParseFloat(matches[3], 64)

			data = append(data, TPSData{
				BlockHeight: blockHeight,
				TotalTxs:    totalTxs,
				TPS:         tps,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// parseOcc1DagCostLogFile 从 CM-EXE 日志文件中解析 DAG 构建耗时数据
// 日志格式: schedule tx batch finished, block 1, success 1000, txs execution cost 10ms, dag building cost 2ms, total used 12ms, tps 83333
func parseOcc1DagCostLogFile(logPath string) ([]DagCostData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`schedule tx batch finished, block (\d+), success \d+, txs execution cost [^,]+, dag building cost ([\d.]+(?:ns|µs|ms|s)),`)

	var data []DagCostData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)

		if len(matches) == 3 {
			blockHeight, _ := strconv.Atoi(matches[1])
			dagCostMs := parseDurationMs(matches[2])

			data = append(data, DagCostData{
				BlockHeight:       blockHeight,
				DagBuildingCostMs: dagCostMs,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// parseOcc2LogFile 从日志文件中解析TPS数据（OCC2调度器）
// 日志格式: simulate with dag finished, block 8, size 1000, time used 41.915583ms, tps 23857.475631437595
func parseOcc2LogFile(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	// 正则表达式匹配: block X, size XXX, ... tps XXXX.XXX
	pattern := regexp.MustCompile(`block (\d+), size (\d+),.*tps ([\d.]+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)

		if len(matches) == 4 {
			blockHeight, _ := strconv.Atoi(matches[1])
			totalTxs, _ := strconv.Atoi(matches[2])
			tps, _ := strconv.ParseFloat(matches[3], 64)

			data = append(data, TPSData{
				BlockHeight: blockHeight,
				TotalTxs:    totalTxs,
				TPS:         tps,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// parseBlockSTMLogFile 从日志文件中解析TPS数据（BlockSTM调度器）
// 日志格式: BlockSTM schedule completed, total time=XXms, total txs=XXX, TPS=XXX.XX, blockheight=XXX
func parseBlockSTMLogFile(logPath string) ([]TPSData, error) {
	return parsePdccLogFileTps(logPath)
}

// parseSpectrumLogFile 从日志文件中解析TPS数据（Spectrum调度器）
// 日志格式: Spectrum schedule completed, total time=XXms, total txs=XXX, TPS=XXX.XX, blockheight=XXX
func parseSpectrumLogFile(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`Spectrum schedule completed, total time=[\d.]+(?:ns|µs|ms|s), total txs=(\d+), TPS=([\d.]+), blockheight=(\d+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		matches := pattern.FindStringSubmatch(scanner.Text())
		if len(matches) != 4 {
			continue
		}

		totalTxs, _ := strconv.Atoi(matches[1])
		tps, _ := strconv.ParseFloat(matches[2], 64)
		blockHeight, _ := strconv.Atoi(matches[3])
		data = append(data, TPSData{
			BlockHeight: blockHeight,
			TotalTxs:    totalTxs,
			TPS:         tps,
		})
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}
	return data, nil
}

// parseSerialLogFile 从日志文件中解析TPS数据（Serial调度器）
// 日志格式: [Serial] schedule tx batch finished, blockheight XXX, success XXX, ..., tps XXX.XXX
func parseSerialLogFile(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`\[Serial\] schedule tx batch finished, blockheight (\d+), success (\d+),.*tps ([\d.]+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)
		if len(matches) == 4 {
			blockHeight, _ := strconv.Atoi(matches[1])
			totalTxs, _ := strconv.Atoi(matches[2])
			tps, _ := strconv.ParseFloat(matches[3], 64)
			data = append(data, TPSData{
				BlockHeight: blockHeight,
				TotalTxs:    totalTxs,
				TPS:         tps,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// parseAriaLogFile 从日志文件中解析TPS数据（Aria调度器）
// 日志格式: Aria schedule completed after X rounds, total time=XXms,
// reserveWrite time=XXms, reserveRead time=XXms, checkConflicts time=XXms,
// total txs=XXX, total executed txs=XXX, TPS=XXX.XX, average commit rate=XX.XX%, blockheight=XXX
func parseAriaLogFile(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`Aria schedule completed after \d+ rounds,.*total txs=(\d+),(?: total executed txs=\d+,)? TPS=([\d.]+), average commit rate=[\d.]+%, blockheight=(\d+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)

		if len(matches) == 4 {
			totalTxs, _ := strconv.Atoi(matches[1])
			tps, _ := strconv.ParseFloat(matches[2], 64)
			blockHeight, _ := strconv.Atoi(matches[3])

			data = append(data, TPSData{
				BlockHeight: blockHeight,
				TotalTxs:    totalTxs,
				TPS:         tps,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// parseAriaAnalysis 从日志文件中解析 Aria 的 blockheight、roundNum、averageCommitRate 和 totalExecutedTxs。
func parseAriaAnalysis(logPath string) ([]SchedulerAnalysisData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`Aria schedule completed after (\d+) rounds,.*total executed txs=(\d+), TPS=[\d.]+, average commit rate=([\d.]+)%, blockheight=(\d+)`)
	var data []SchedulerAnalysisData
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		matches := pattern.FindStringSubmatch(scanner.Text())
		if len(matches) != 5 {
			continue
		}

		roundNum, _ := strconv.Atoi(matches[1])
		totalExecutedTxs, _ := strconv.Atoi(matches[2])
		averageCommitRate, _ := strconv.ParseFloat(matches[3], 64)
		blockHeight, _ := strconv.Atoi(matches[4])
		data = append(data, SchedulerAnalysisData{
			BlockHeight:       blockHeight,
			RoundNum:          roundNum,
			AverageCommitRate: averageCommitRate,
			TotalExecutedTxs:  totalExecutedTxs,
		})
	}

	return data, scanner.Err()
}

// parseSdccDemoLogFile 从日志文件中解析TPS数据（SdccDemo调度器）
// 日志格式: SDCCDemo schedule completed, total time=XXms, total txs=XXX, TPS=XXX.XX, blockheight=XXX
func parseSdccDemoLogFile(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`SDCCDemo schedule completed, total time=[\d.]+(?:ns|µs|ms|s), total txs=(\d+), TPS=([\d.]+), blockheight=(\d+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)

		if len(matches) == 4 {
			totalTxs, _ := strconv.Atoi(matches[1])
			tps, _ := strconv.ParseFloat(matches[2], 64)
			blockHeight, _ := strconv.Atoi(matches[3])

			data = append(data, TPSData{
				BlockHeight: blockHeight,
				TotalTxs:    totalTxs,
				TPS:         tps,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// parseSdccLogFile 从日志文件中解析TPS数据（SDCC调度器）
// 日志格式: SDCC schedule completed, total time=XXms, exec time=XXms, build+detect time=XXms, prefix commit time=XXms, wave re-execution time=XXms, total txs=XXX, TPS=XXX.XX, blockheight=XXX
func parseSdccLogFile(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	// The two timing fields after build+detect were added to the SDCC log in a
	// later version. Keep them optional so logs from both versions can be read.
	pattern := regexp.MustCompile(`SDCC schedule completed, total time=[^,]+, exec time=[^,]+, build\+detect time=[^,]+,(?: prefix commit time=[^,]+, wave re-execution time=[^,]+,)? total txs=(\d+), TPS=([\d.]+), blockheight=(\d+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)

		if len(matches) == 4 {
			totalTxs, _ := strconv.Atoi(matches[1])
			tps, _ := strconv.ParseFloat(matches[2], 64)
			blockHeight, _ := strconv.Atoi(matches[3])

			data = append(data, TPSData{
				BlockHeight: blockHeight,
				TotalTxs:    totalTxs,
				TPS:         tps,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// SdccPhaseTimeData 存储 SDCC 四个阶段的耗时数据。
type SdccPhaseTimeData struct {
	BlockHeight         int
	ExecTime            float64 // ms
	BuildDetectTime     float64
	PrefixCommitTime    float64
	WaveReExecutionTime float64
}

// parseSdccPhaseTime 从 SDCC schedule completed 日志中解析四个阶段的耗时。
func parseSdccPhaseTime(logPath string) ([]SdccPhaseTimeData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(
		`SDCC schedule completed, total time=[^,]+, exec time=([^,]+), ` +
			`build\+detect time=([^,]+), prefix commit time=([^,]+), ` +
			`wave re-execution time=([^,]+), total txs=\d+, TPS=[\d.]+, blockheight=(\d+)`,
	)

	var data []SdccPhaseTimeData
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		matches := pattern.FindStringSubmatch(scanner.Text())
		if len(matches) != 6 {
			continue
		}

		blockHeight, _ := strconv.Atoi(matches[5])
		data = append(data, SdccPhaseTimeData{
			BlockHeight:         blockHeight,
			ExecTime:            parseDurationMs(matches[1]),
			BuildDetectTime:     parseDurationMs(matches[2]),
			PrefixCommitTime:    parseDurationMs(matches[3]),
			WaveReExecutionTime: parseDurationMs(matches[4]),
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}
	return data, nil
}

// parseGraphLogFile 从日志文件中解析TPS数据（Graph调度器）
// 日志格式: Graph schedule completed after X rounds, total time=XXms, total txs=XXX, total executed txs=XXX, TPS=XXX.XX, average commit rate=XX.XX%, blockheight=XXX
func parseGraphLogFile(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	// average commit rate 为新版 Graph 调度器日志字段；保留可选匹配以兼容旧日志。
	pattern := regexp.MustCompile(`Graph schedule completed after \d+ rounds,.*total txs=(\d+),(?: total executed txs=\d+,)? TPS=([\d.]+),(?:\s*average commit rate=[\d.]+%,)?(?:\s*avgDensity=[\d.]+,)?\s*blockheight=(\d+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)

		if len(matches) == 4 {
			totalTxs, _ := strconv.Atoi(matches[1])
			tps, _ := strconv.ParseFloat(matches[2], 64)
			blockHeight, _ := strconv.Atoi(matches[3])

			data = append(data, TPSData{
				BlockHeight: blockHeight,
				TotalTxs:    totalTxs,
				TPS:         tps,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// parseGraphAnalysis 从日志文件中解析 Graph 的 blockheight、roundNum、averageCommitRate 和 totalExecutedTxs。
func parseGraphAnalysis(logPath string) ([]SchedulerAnalysisData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`Graph schedule completed after (\d+) rounds,.*total executed txs=(\d+), TPS=[\d.]+, average commit rate=([\d.]+)%, blockheight=(\d+)`)
	var data []SchedulerAnalysisData
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		matches := pattern.FindStringSubmatch(scanner.Text())
		if len(matches) != 5 {
			continue
		}

		roundNum, _ := strconv.Atoi(matches[1])
		totalExecutedTxs, _ := strconv.Atoi(matches[2])
		averageCommitRate, _ := strconv.ParseFloat(matches[3], 64)
		blockHeight, _ := strconv.Atoi(matches[4])
		data = append(data, SchedulerAnalysisData{
			BlockHeight:       blockHeight,
			RoundNum:          roundNum,
			AverageCommitRate: averageCommitRate,
			TotalExecutedTxs:  totalExecutedTxs,
		})
	}

	return data, scanner.Err()
}

// parseReorderLogFile 从日志文件中解析TPS数据（Reorder调度器）
// 日志格式: schedule tx batch finished, block 7, success 1000, txs pre-execution cost 23.903252ms, ... tps 19649.08695605187
func parseReorderLogFile(logPath string) ([]TPSData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	// 正则表达式匹配: block X, success XXX, ... tps XXXX.XXX
	pattern := regexp.MustCompile(`block (\d+), success (\d+),.*tps ([\d.]+)`)

	var data []TPSData
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindStringSubmatch(line)

		if len(matches) == 4 {
			blockHeight, _ := strconv.Atoi(matches[1])
			totalTxs, _ := strconv.Atoi(matches[2])
			tps, _ := strconv.ParseFloat(matches[3], 64)

			data = append(data, TPSData{
				BlockHeight: blockHeight,
				TotalTxs:    totalTxs,
				TPS:         tps,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}

	return data, nil
}

// RoundNumData 存储区块高度与轮次数据
type RoundNumData struct {
	BlockHeight int
	RoundNum    int
}

// SchedulerAnalysisData 存储调度器的区块高度、轮次和平均提交率数据。
type SchedulerAnalysisData struct {
	BlockHeight       int
	RoundNum          int
	AverageCommitRate float64
	TotalExecutedTxs  int
}

// GraphDensityData 存储 EDCC(Graph) 调度器区块高度与平均图密度数据
type GraphDensityData struct {
	BlockHeight int
	AvgDensity  float64
}

// parseGraphDensity 从日志文件中解析 EDCC(Graph) 的 blockheight 和 avgDensity
// 日志格式: Graph schedule completed after X rounds, total time=Xms, total txs=XXX, TPS=XX.XX, avgDensity=0.XXXX, blockheight=XXX
func parseGraphDensity(logPath string) ([]GraphDensityData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`Graph schedule completed after \d+ rounds,.*avgDensity=([\d.]+),\s*blockheight=(\d+)`)

	var data []GraphDensityData
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		m := pattern.FindStringSubmatch(scanner.Text())
		if len(m) == 3 {
			avgDensity, _ := strconv.ParseFloat(m[1], 64)
			blockHeight, _ := strconv.Atoi(m[2])
			data = append(data, GraphDensityData{BlockHeight: blockHeight, AvgDensity: avgDensity})
		}
	}
	return data, scanner.Err()
}

// createGraphDensityLineChart 创建 blockheight vs avgDensity 折线图
func createGraphDensityLineChart(data []GraphDensityData) *charts.Line {
	line := charts.NewLine()
	line.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{
			Title:    "EDCC(Graph) 调度器: Block Height vs Average Graph Density",
			Subtitle: "区块高度与平均图密度的关系",
		}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{Type: "slider", Start: 0, End: 100}),
	)

	xAxis := make([]string, len(data))
	items := make([]opts.LineData, len(data))
	for i, d := range data {
		xAxis[i] = fmt.Sprintf("%d", d.BlockHeight)
		items[i] = opts.LineData{Value: d.AvgDensity * 100}
	}

	line.SetXAxis(xAxis).
		AddSeries("avgDensity", items).
		SetSeriesOptions(
			charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{Name: "平均值", Type: "average"}),
		)
	return line
}

// parsePdccRoundNum 从日志文件中解析 PDCC 的 blockheight 和 roundNum
// 日志格式: PDCC schedule completed after X rounds, total time=XXms, total txs=XXX, TPS=XXX.XX, average commit rate=XX.XX%, blockheight=XXX
func parsePdccRoundNum(logPath string) ([]RoundNumData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`PDCC schedule completed after (\d+) rounds,.*blockheight=(\d+)`)

	var data []RoundNumData
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		m := pattern.FindStringSubmatch(scanner.Text())
		if len(m) == 3 {
			roundNum, _ := strconv.Atoi(m[1])
			blockHeight, _ := strconv.Atoi(m[2])
			data = append(data, RoundNumData{BlockHeight: blockHeight, RoundNum: roundNum})
		}
	}
	return data, scanner.Err()
}

// createRoundNumLineChart 创建 blockheight vs roundNum 折线图
func createRoundNumLineChart(data []RoundNumData) *charts.Line {
	line := charts.NewLine()
	line.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{
			Title:    "PDCC 调度器: Block Height vs Round Number",
			Subtitle: "区块高度与执行轮次的关系",
		}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{Type: "slider", Start: 0, End: 100}),
	)

	xAxis := make([]string, len(data))
	items := make([]opts.LineData, len(data))
	for i, d := range data {
		xAxis[i] = fmt.Sprintf("%d", d.BlockHeight)
		items[i] = opts.LineData{Value: d.RoundNum}
	}

	line.SetXAxis(xAxis).
		AddSeries("RoundNum", items).
		SetSeriesOptions(
			charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{Name: "平均值", Type: "average"}),
		)
	return line
}

// PdccCommitRateData 存储 PDCC(WRIA) 调度器区块高度与平均提交率数据
type PdccCommitRateData struct {
	BlockHeight       int
	AverageCommitRate float64 // 百分比数值（如 87.33 表示 87.33%）
}

// parsePdccCommitRate 从日志文件中解析 PDCC(WRIA) 的 blockheight 和 average commit rate
// 日志格式: PDCC schedule completed after X rounds, total time=Xms, total txs=XXX, TPS=XX.XX, average commit rate=XX.XX%, blockheight=XXX
// 兼容旧版 WRIA 前缀的日志。
func parsePdccCommitRate(logPath string) ([]PdccCommitRateData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`(?:PDCC|WRIA) schedule completed after \d+ rounds,.*average commit rate=([\d.]+)%, blockheight=(\d+)`)

	var data []PdccCommitRateData
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		m := pattern.FindStringSubmatch(scanner.Text())
		if len(m) == 3 {
			averageCommitRate, _ := strconv.ParseFloat(m[1], 64)
			blockHeight, _ := strconv.Atoi(m[2])
			data = append(data, PdccCommitRateData{BlockHeight: blockHeight, AverageCommitRate: averageCommitRate})
		}
	}
	return data, scanner.Err()
}

// createPdccCommitRateLineChart 创建 blockheight vs average commit rate 折线图
func createPdccCommitRateLineChart(data []PdccCommitRateData) *charts.Line {
	line := charts.NewLine()
	line.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{
			Title:    "PDCC 调度器: Block Height vs Average Commit Rate",
			Subtitle: "区块高度与平均提交率(%)的关系",
		}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{Type: "slider", Start: 0, End: 100}),
		charts.WithYAxisOpts(opts.YAxis{Name: "Average Commit Rate (%)"}),
	)

	xAxis := make([]string, len(data))
	items := make([]opts.LineData, len(data))
	for i, d := range data {
		xAxis[i] = fmt.Sprintf("%d", d.BlockHeight)
		items[i] = opts.LineData{Value: d.AverageCommitRate}
	}

	line.SetXAxis(xAxis).
		AddSeries("Average Commit Rate (%)", items).
		SetSeriesOptions(
			charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{Name: "平均值", Type: "average"}),
		)
	return line
}

// parseAriaCommitRate 从日志文件中解析 Aria 的 blockheight 和 average commit rate
// 日志格式: Aria schedule completed after X rounds, total time=Xms, reserveWrite time=Xms, reserveRead time=Xms, checkConflicts time=Xms, total txs=XXX, total executed txs=XXX, TPS=XX.XX, average commit rate=XX.XX%, blockheight=XXX
func parseAriaCommitRate(logPath string) ([]PdccCommitRateData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(`Aria schedule completed after \d+ rounds,.*average commit rate=([\d.]+)%, blockheight=(\d+)`)

	var data []PdccCommitRateData
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		m := pattern.FindStringSubmatch(scanner.Text())
		if len(m) == 3 {
			averageCommitRate, _ := strconv.ParseFloat(m[1], 64)
			blockHeight, _ := strconv.Atoi(m[2])
			data = append(data, PdccCommitRateData{BlockHeight: blockHeight, AverageCommitRate: averageCommitRate})
		}
	}
	return data, scanner.Err()
}

// createAriaCommitRateLineChart 创建 Aria 的 blockheight vs average commit rate 折线图
func createAriaCommitRateLineChart(data []PdccCommitRateData) *charts.Line {
	line := charts.NewLine()
	line.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{
			Title:    "Aria 调度器: Block Height vs Average Commit Rate",
			Subtitle: "区块高度与平均提交率(%)的关系",
		}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{Type: "slider", Start: 0, End: 100}),
		charts.WithYAxisOpts(opts.YAxis{Name: "Average Commit Rate (%)"}),
	)

	xAxis := make([]string, len(data))
	items := make([]opts.LineData, len(data))
	for i, d := range data {
		xAxis[i] = fmt.Sprintf("%d", d.BlockHeight)
		items[i] = opts.LineData{Value: d.AverageCommitRate}
	}

	line.SetXAxis(xAxis).
		AddSeries("Average Commit Rate (%)", items).
		SetSeriesOptions(
			charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{Name: "平均值", Type: "average"}),
		)
	return line
}

// createSchedulerAnalysisCharts 创建调度器的 roundNum、averageCommitRate 和 totalExecutedTxs 随区块高度变化的折线图。
func createSchedulerAnalysisCharts(data []SchedulerAnalysisData, schedulerName string) (*charts.Line, *charts.Line, *charts.Line) {
	xAxis := make([]string, len(data))
	roundItems := make([]opts.LineData, len(data))
	commitRateItems := make([]opts.LineData, len(data))
	totalExecutedTxsItems := make([]opts.LineData, len(data))
	for i, d := range data {
		xAxis[i] = fmt.Sprintf("%d", d.BlockHeight)
		roundItems[i] = opts.LineData{Value: d.RoundNum}
		commitRateItems[i] = opts.LineData{Value: d.AverageCommitRate}
		totalExecutedTxsItems[i] = opts.LineData{Value: d.TotalExecutedTxs}
	}

	roundChart := charts.NewLine()
	roundChart.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{Title: fmt.Sprintf("%s 调度器: Block Height vs Round Number", schedulerName), Subtitle: "区块高度与执行轮次的关系"}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{Type: "slider", Start: 0, End: 100}),
	)
	roundChart.SetXAxis(xAxis).
		AddSeries("RoundNum", roundItems).
		SetSeriesOptions(charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{Name: "平均值", Type: "average"}))

	commitRateChart := charts.NewLine()
	commitRateChart.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{Title: fmt.Sprintf("%s 调度器: Block Height vs Average Commit Rate", schedulerName), Subtitle: "区块高度与平均提交率(%)的关系"}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{Type: "slider", Start: 0, End: 100}),
		charts.WithYAxisOpts(opts.YAxis{Name: "Average Commit Rate (%)"}),
	)
	commitRateChart.SetXAxis(xAxis).
		AddSeries("Average Commit Rate (%)", commitRateItems).
		SetSeriesOptions(charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{Name: "平均值", Type: "average"}))

	totalExecutedTxsChart := charts.NewLine()
	totalExecutedTxsChart.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{Title: fmt.Sprintf("%s 调度器: Block Height vs Total Executed Transactions", schedulerName), Subtitle: "区块高度与包含重试在内的执行交易总数的关系"}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{Type: "slider", Start: 0, End: 100}),
		charts.WithYAxisOpts(opts.YAxis{Name: "Total Executed Transactions"}),
	)
	totalExecutedTxsChart.SetXAxis(xAxis).
		AddSeries("Total Executed Transactions", totalExecutedTxsItems).
		SetSeriesOptions(charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{Name: "平均值", Type: "average"}))

	return roundChart, commitRateChart, totalExecutedTxsChart
}

// PhaseTimeData 存储 PDCC 7个阶段的耗时数据
type PhaseTimeData struct {
	BlockHeight          int
	Phase1Selection      float64 // ms
	Phase2Execution      float64
	Phase3Merging        float64
	Phase4ConflictDetect float64
	Phase5Revalidation   float64
	Phase6Commit         float64
	Phase7TxReset        float64
}

// EdccPhaseTimeData 存储 EDCC(Graph) 调度器 5 个核心阶段的耗时数据。
type EdccPhaseTimeData struct {
	BlockHeight      int
	Phase1Selection  float64 // ms
	Phase2Execution  float64
	Phase3GraphBuild float64
	Phase4Mark       float64
	Phase5Commit     float64
}

// parseDurationMs 将 Go duration 字符串解析为毫秒
func parseDurationMs(s string) float64 {
	// 支持 ns, µs, ms, s
	if len(s) == 0 {
		return 0
	}
	if s[len(s)-2:] == "ms" {
		v, _ := strconv.ParseFloat(s[:len(s)-2], 64)
		return v
	}
	if len(s) >= 3 && s[len(s)-3:] == "µs" {
		v, _ := strconv.ParseFloat(s[:len(s)-3], 64)
		return v / 1000
	}
	if len(s) >= 2 && s[len(s)-2:] == "ns" {
		v, _ := strconv.ParseFloat(s[:len(s)-2], 64)
		return v / 1e6
	}
	if s[len(s)-1:] == "s" {
		v, _ := strconv.ParseFloat(s[:len(s)-1], 64)
		return v * 1000
	}
	return 0
}

// parsePdccMetadataPhase10 从日志文件中解析 blockheight 与 phase10(roundCommitStats) 耗时（ms）
// 通过 "WRIA schedule completed ... blockheight=XXX" 与紧随其后的 "WRIA phase time ... phase10(roundCommitStats)=YYY" 配对。
func parsePdccMetadataPhase10(logPath string) ([]PdccMetadataData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	completedPattern := regexp.MustCompile(`WRIA schedule completed after \d+ rounds,.*blockheight=(\d+)`)
	phase10Pattern := regexp.MustCompile(`phase10\(roundCommitStats\)=([\d.]+(?:ns|µs|ms|s))`)

	var (
		data            []PdccMetadataData
		lastBlockHeight int
		hasBlockHeight  bool
	)

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()

		if m := completedPattern.FindStringSubmatch(line); len(m) == 2 {
			lastBlockHeight, _ = strconv.Atoi(m[1])
			hasBlockHeight = true
			continue
		}

		if m := phase10Pattern.FindStringSubmatch(line); len(m) == 2 {
			if !hasBlockHeight {
				continue
			}
			hasBlockHeight = false
			data = append(data, PdccMetadataData{
				BlockHeight:            lastBlockHeight,
				RoundCommitStatsCostMs: parseDurationMs(m[1]),
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取文件错误: %w", err)
	}
	return data, nil
}

// parsePdccPhaseTime 从日志文件中解析 PDCC 7个阶段的耗时数据
// 日志格式: PDCC phase time: phase1(selection)=XX phase2(execution)=XX phase3(merging)=XX phase4(conflictDetection)=XX phase5(revalidation)=XX phase6(commit)=XX phase7(txReset)=XX
func parsePdccPhaseTime(logPath string) ([]PhaseTimeData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	pattern := regexp.MustCompile(
		`phase1\(selection\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase2\(execution\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase3\(merging\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase4\(conflictDetection\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase5\(revalidation\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase6\(commit\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase7\(txReset\)=([\d.]+(?:ns|µs|ms|s))`,
	)
	blockHeightPattern := regexp.MustCompile(`blockheight=(\d+)`)

	var data []PhaseTimeData
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		m := pattern.FindStringSubmatch(line)
		if len(m) == 8 {
			blockHeight := 0
			if bm := blockHeightPattern.FindStringSubmatch(line); len(bm) == 2 {
				blockHeight, _ = strconv.Atoi(bm[1])
			}
			data = append(data, PhaseTimeData{
				BlockHeight:          blockHeight,
				Phase1Selection:      parseDurationMs(m[1]),
				Phase2Execution:      parseDurationMs(m[2]),
				Phase3Merging:        parseDurationMs(m[3]),
				Phase4ConflictDetect: parseDurationMs(m[4]),
				Phase5Revalidation:   parseDurationMs(m[5]),
				Phase6Commit:         parseDurationMs(m[6]),
				Phase7TxReset:        parseDurationMs(m[7]),
			})
		}
	}
	return data, scanner.Err()
}

// createInteractivePieChartHTML 生成带联动的交互式HTML：上方饼图根据下方TPS折线图的DataZoom区间动态更新
func createInteractivePieChartHTML(phaseData []PhaseTimeData, tpsData []TPSData, outputPath string) error {
	// 序列化 phaseData 为 JS 数组
	var phaseBuf strings.Builder
	phaseBuf.WriteString("[")
	for i, d := range phaseData {
		label := fmt.Sprintf("%d", d.BlockHeight)
		if d.BlockHeight == 0 {
			label = fmt.Sprintf("%d", i+1)
		}
		if i > 0 {
			phaseBuf.WriteString(",")
		}
		fmt.Fprintf(&phaseBuf, `{"idx":%d,"label":"%s","p1":%f,"p2":%f,"p3":%f,"p4":%f,"p5":%f,"p6":%f,"p7":%f}`,
			i, label,
			d.Phase1Selection, d.Phase2Execution, d.Phase3Merging,
			d.Phase4ConflictDetect, d.Phase5Revalidation,
			d.Phase6Commit, d.Phase7TxReset)
	}
	phaseBuf.WriteString("]")
	phaseJS := phaseBuf.String()

	// 序列化 tpsData 为 JS 数组
	var tpsBuf strings.Builder
	tpsBuf.WriteString("[")
	for i, d := range tpsData {
		if i > 0 {
			tpsBuf.WriteString(",")
		}
		fmt.Fprintf(&tpsBuf, `{"blockHeight":%d,"tps":%f}`, d.BlockHeight, d.TPS)
	}
	tpsBuf.WriteString("]")
	tpsJS := tpsBuf.String()

	html := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<title>PDCC 阶段耗时分析</title>
<script src="https://cdn.jsdelivr.net/npm/echarts@5/dist/echarts.min.js"></script>
<style>
body { margin: 0; padding: 16px; background: #fff; font-family: sans-serif; }
h2 { text-align: center; margin-bottom: 4px; }
#info { text-align: center; color: #666; margin-bottom: 12px; font-size: 13px; }
#pieChart { width: 100%%; height: 420px; }
#lineChart { width: 100%%; height: 320px; margin-top: 16px; }
</style>
</head>
<body>
<h2>PDCC 各阶段平均耗时分布</h2>
<div id="info">拖动下方折线图的滑块选择区间，饼图将自动更新</div>
<div id="pieChart"></div>
<div id="lineChart"></div>
<script>
var phaseData = %s;
var tpsData = %s;
var phaseNames = ["1.Selection","2.Execution","3.Merging","4.ConflictDetection","5.Revalidation","6.Commit","7.TxReset"];
var phaseKeys = ["p1","p2","p3","p4","p5","p6","p7"];

var pieChart = echarts.init(document.getElementById('pieChart'));
var lineChart = echarts.init(document.getElementById('lineChart'));

function calcPieData(startIdx, endIdx) {
    var sums = [0,0,0,0,0,0,0];
    var count = 0;
    for (var i = startIdx; i <= endIdx && i < phaseData.length; i++) {
        for (var j = 0; j < 7; j++) {
            sums[j] += phaseData[i][phaseKeys[j]];
        }
        count++;
    }
    if (count === 0) return [];
    return phaseNames.map(function(name, j) {
        var avg = sums[j] / count;
        return { name: name + '(' + avg.toFixed(3) + 'ms)', value: avg };
    });
}

function updatePie(startPct, endPct) {
    var total = phaseData.length;
    var startIdx = Math.round(startPct / 100 * total);
    var endIdx = Math.round(endPct / 100 * total) - 1;
    if (startIdx < 0) startIdx = 0;
    if (endIdx >= total) endIdx = total - 1;
    if (startIdx > endIdx) return;
    var count = endIdx - startIdx + 1;
    var items = calcPieData(startIdx, endIdx);
    pieChart.setOption({
        title: [{
            text: 'PDCC 各阶段平均耗时分布',
            subtext: '基于区块索引 ' + startIdx + ' ~ ' + endIdx + ' 共 ' + count + ' 个区块',
            left: 'center'
        }],
        series: [{ data: items }]
    });
}

// 初始化饼图
pieChart.setOption({
    tooltip: { formatter: '{b}: {d}%%' },
    legend: { orient: 'vertical', right: '5%%', top: '20%%' },
    series: [{
        type: 'pie',
        radius: '60%%',
        center: ['40%%', '55%%'],
        data: calcPieData(0, phaseData.length - 1),
        label: { formatter: '{b}' }
    }]
});

// 初始化折线图
var tpsXAxis = tpsData.map(function(d) { return d.blockHeight > 0 ? String(d.blockHeight) : ''; });
var tpsValues = tpsData.map(function(d) { return d.tps; });

lineChart.setOption({
    title: [{ text: 'PDCC TPS 折线图', left: 'center' }],
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: tpsXAxis, name: 'Block Height' },
    yAxis: { type: 'value', name: 'TPS' },
    dataZoom: [
        { type: 'slider', start: 0, end: 100, bottom: 10 },
        { type: 'inside', start: 0, end: 100 }
    ],
    series: [{
        name: 'TPS',
        type: 'line',
        data: tpsValues,
        smooth: true,
        markLine: { data: [{ type: 'average', name: '平均值' }] }
    }]
});

// 联动：折线图 DataZoom 变化时更新饼图
lineChart.on('datazoom', function(params) {
    var start = 0, end = 100;
    if (params.batch) {
        start = params.batch[0].start;
        end = params.batch[0].end;
    } else {
        start = params.start !== undefined ? params.start : start;
        end = params.end !== undefined ? params.end : end;
    }
    // TPS 和 phaseData 按索引对齐，用 TPS 的区间比例映射到 phaseData
    var tpsTotal = tpsData.length;
    var phaseTotal = phaseData.length;
    var tpsStart = Math.round(start / 100 * tpsTotal);
    var tpsEnd = Math.round(end / 100 * tpsTotal) - 1;
    // 将 TPS 区间映射到 phaseData 区间（按比例）
    var phaseStart = Math.round(tpsStart / tpsTotal * phaseTotal);
    var phaseEnd = Math.round((tpsEnd + 1) / tpsTotal * phaseTotal) - 1;
    if (phaseStart < 0) phaseStart = 0;
    if (phaseEnd >= phaseTotal) phaseEnd = phaseTotal - 1;
    updatePie(start, end);
});

window.addEventListener('resize', function() {
    pieChart.resize();
    lineChart.resize();
});
</script>
</body>
</html>`, phaseJS, tpsJS)

	f, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("创建输出文件失败: %w", err)
	}
	defer f.Close()
	_, err = f.WriteString(html)
	return err
}

// parseEdccPhaseTime 从日志文件中解析 EDCC(Graph) 调度器 5 个核心阶段的耗时数据。
// blockheight 来自上一条 "Graph schedule completed ... blockheight=X" 日志。
func parseEdccPhaseTime(logPath string) ([]EdccPhaseTimeData, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, fmt.Errorf("无法打开日志文件: %w", err)
	}
	defer file.Close()

	blockHeightPattern := regexp.MustCompile(`Graph schedule completed.*blockheight=(\d+)`)
	phasePattern := regexp.MustCompile(
		`Graph phase time: ` +
			`phase1\(selection\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase2\(execution\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase3\(graphBuild\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase4\(mark\)=([\d.]+(?:ns|µs|ms|s)) ` +
			`phase5\(commit\)=([\d.]+(?:ns|µs|ms|s))`,
	)

	var data []EdccPhaseTimeData
	scanner := bufio.NewScanner(file)
	lastBlockHeight := 0
	hasBlockHeight := false

	for scanner.Scan() {
		line := scanner.Text()
		if bm := blockHeightPattern.FindStringSubmatch(line); len(bm) == 2 {
			lastBlockHeight, _ = strconv.Atoi(bm[1])
			hasBlockHeight = true
			continue
		}
		m := phasePattern.FindStringSubmatch(line)
		if len(m) == 6 {
			bh := 0
			if hasBlockHeight {
				bh = lastBlockHeight
				hasBlockHeight = false
			}
			data = append(data, EdccPhaseTimeData{
				BlockHeight:      bh,
				Phase1Selection:  parseDurationMs(m[1]),
				Phase2Execution:  parseDurationMs(m[2]),
				Phase3GraphBuild: parseDurationMs(m[3]),
				Phase4Mark:       parseDurationMs(m[4]),
				Phase5Commit:     parseDurationMs(m[5]),
			})
		}
	}
	return data, scanner.Err()
}

// createInteractiveEdccPieChartHTML 生成 EDCC(Graph) 联动 HTML：上方 5 阶段饼图随下方 TPS 折线图区间联动。
// 样式与 createInteractivePieChartHTML 保持一致，仅阶段标签和标题换为 EDCC 语义。
func createInteractiveEdccPieChartHTML(phaseData []EdccPhaseTimeData, tpsData []TPSData, outputPath string) error {
	var phaseBuf strings.Builder
	phaseBuf.WriteString("[")
	for i, d := range phaseData {
		label := fmt.Sprintf("%d", d.BlockHeight)
		if d.BlockHeight == 0 {
			label = fmt.Sprintf("%d", i+1)
		}
		if i > 0 {
			phaseBuf.WriteString(",")
		}
		fmt.Fprintf(&phaseBuf, `{"idx":%d,"label":"%s","p1":%f,"p2":%f,"p3":%f,"p4":%f,"p5":%f}`,
			i, label,
			d.Phase1Selection, d.Phase2Execution, d.Phase3GraphBuild,
			d.Phase4Mark, d.Phase5Commit)
	}
	phaseBuf.WriteString("]")
	phaseJS := phaseBuf.String()

	var tpsBuf strings.Builder
	tpsBuf.WriteString("[")
	for i, d := range tpsData {
		if i > 0 {
			tpsBuf.WriteString(",")
		}
		fmt.Fprintf(&tpsBuf, `{"blockHeight":%d,"tps":%f}`, d.BlockHeight, d.TPS)
	}
	tpsBuf.WriteString("]")
	tpsJS := tpsBuf.String()

	html := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<title>EDCC 阶段耗时分析</title>
<script src="https://cdn.jsdelivr.net/npm/echarts@5/dist/echarts.min.js"></script>
<style>
body { margin: 0; padding: 16px; background: #fff; font-family: sans-serif; }
h2 { text-align: center; margin-bottom: 4px; }
#info { text-align: center; color: #666; margin-bottom: 12px; font-size: 13px; }
#pieChart { width: 100%%; height: 420px; }
#lineChart { width: 100%%; height: 320px; margin-top: 16px; }
</style>
</head>
<body>
<h2>EDCC 各阶段平均耗时分布</h2>
<div id="info">拖动下方折线图的滑块选择区间，饼图将自动更新</div>
<div id="pieChart"></div>
<div id="lineChart"></div>
<script>
var phaseData = %s;
var tpsData = %s;
var phaseNames = ["1.Selection","2.Execution","3.GraphBuild","4.Mark","5.Commit"];
var phaseKeys = ["p1","p2","p3","p4","p5"];

var pieChart = echarts.init(document.getElementById('pieChart'));
var lineChart = echarts.init(document.getElementById('lineChart'));

function calcPieData(startIdx, endIdx) {
    var sums = [0,0,0,0,0];
    var count = 0;
    for (var i = startIdx; i <= endIdx && i < phaseData.length; i++) {
        for (var j = 0; j < 5; j++) {
            sums[j] += phaseData[i][phaseKeys[j]];
        }
        count++;
    }
    if (count === 0) return [];
    return phaseNames.map(function(name, j) {
        var avg = sums[j] / count;
        return { name: name + '(' + avg.toFixed(3) + 'ms)', value: avg };
    });
}

function updatePie(startPct, endPct) {
    var total = phaseData.length;
    var startIdx = Math.round(startPct / 100 * total);
    var endIdx = Math.round(endPct / 100 * total) - 1;
    if (startIdx < 0) startIdx = 0;
    if (endIdx >= total) endIdx = total - 1;
    if (startIdx > endIdx) return;
    var count = endIdx - startIdx + 1;
    var items = calcPieData(startIdx, endIdx);
    pieChart.setOption({
        title: [{
            text: 'EDCC 各阶段平均耗时分布',
            subtext: '基于区块索引 ' + startIdx + ' ~ ' + endIdx + ' 共 ' + count + ' 个区块',
            left: 'center'
        }],
        series: [{ data: items }]
    });
}

pieChart.setOption({
    tooltip: { formatter: '{b}: {d}%%' },
    legend: { orient: 'vertical', right: '5%%', top: '20%%' },
    series: [{
        type: 'pie',
        radius: '60%%',
        center: ['40%%', '55%%'],
        data: calcPieData(0, phaseData.length - 1),
        label: { formatter: '{b}' }
    }]
});

var tpsXAxis = tpsData.map(function(d) { return d.blockHeight > 0 ? String(d.blockHeight) : ''; });
var tpsValues = tpsData.map(function(d) { return d.tps; });

lineChart.setOption({
    title: [{ text: 'EDCC TPS 折线图', left: 'center' }],
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: tpsXAxis, name: 'Block Height' },
    yAxis: { type: 'value', name: 'TPS' },
    dataZoom: [
        { type: 'slider', start: 0, end: 100, bottom: 10 },
        { type: 'inside', start: 0, end: 100 }
    ],
    series: [{
        name: 'TPS',
        type: 'line',
        data: tpsValues,
        smooth: true,
        markLine: { data: [{ type: 'average', name: '平均值' }] }
    }]
});

lineChart.on('datazoom', function(params) {
    var start = 0, end = 100;
    if (params.batch) {
        start = params.batch[0].start;
        end = params.batch[0].end;
    } else {
        start = params.start !== undefined ? params.start : start;
        end = params.end !== undefined ? params.end : end;
    }
    var tpsTotal = tpsData.length;
    var phaseTotal = phaseData.length;
    var tpsStart = Math.round(start / 100 * tpsTotal);
    var tpsEnd = Math.round(end / 100 * tpsTotal) - 1;
    var phaseStart = Math.round(tpsStart / tpsTotal * phaseTotal);
    var phaseEnd = Math.round((tpsEnd + 1) / tpsTotal * phaseTotal) - 1;
    if (phaseStart < 0) phaseStart = 0;
    if (phaseEnd >= phaseTotal) phaseEnd = phaseTotal - 1;
    updatePie(start, end);
});

window.addEventListener('resize', function() {
    pieChart.resize();
    lineChart.resize();
});
</script>
</body>
</html>`, phaseJS, tpsJS)

	f, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("创建输出文件失败: %w", err)
	}
	defer f.Close()
	_, err = f.WriteString(html)
	return err
}

// createInteractiveSdccPieChartHTML 生成 SDCC 四阶段耗时饼图及 TPS 折线图。
func createInteractiveSdccPieChartHTML(phaseData []SdccPhaseTimeData, tpsData []TPSData, outputPath string) error {
	var phaseBuf strings.Builder
	phaseBuf.WriteString("[")
	for i, d := range phaseData {
		if i > 0 {
			phaseBuf.WriteString(",")
		}
		fmt.Fprintf(&phaseBuf, `{"blockHeight":%d,"p1":%f,"p2":%f,"p3":%f,"p4":%f}`,
			d.BlockHeight, d.ExecTime, d.BuildDetectTime, d.PrefixCommitTime, d.WaveReExecutionTime)
	}
	phaseBuf.WriteString("]")

	var tpsBuf strings.Builder
	tpsBuf.WriteString("[")
	for i, d := range tpsData {
		if i > 0 {
			tpsBuf.WriteString(",")
		}
		fmt.Fprintf(&tpsBuf, `{"blockHeight":%d,"tps":%f}`, d.BlockHeight, d.TPS)
	}
	tpsBuf.WriteString("]")

	html := fmt.Sprintf(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>SDCC 阶段耗时分析</title>
<script src="https://cdn.jsdelivr.net/npm/echarts@5/dist/echarts.min.js"></script>
<style>body{margin:0;padding:16px;font-family:sans-serif}#pieChart{width:100%%;height:420px}#lineChart{width:100%%;height:320px;margin-top:16px}</style>
</head><body><div id="pieChart"></div><div id="lineChart"></div><script>
var phaseData=%s, tpsData=%s;
var names=["Exec","Build+Detect","Prefix Commit","Wave Re-execution"], keys=["p1","p2","p3","p4"];
var pie=echarts.init(document.getElementById('pieChart')), line=echarts.init(document.getElementById('lineChart'));
function pieData(start,end){var sums=[0,0,0,0], count=0; for(var i=start;i<=end&&i<phaseData.length;i++){for(var j=0;j<4;j++)sums[j]+=phaseData[i][keys[j]];count++;} if(!count)return []; return names.map(function(n,j){var v=sums[j]/count;return{name:n+'('+v.toFixed(3)+'ms)',value:v};});}
function update(start,end){var total=phaseData.length, a=Math.max(0,Math.round(start/100*total)), b=Math.min(total-1,Math.round(end/100*total)-1);if(a>b)return;pie.setOption({title:{text:'SDCC 四阶段平均耗时分布',subtext:'区块索引 '+a+' ~ '+b+'，共 '+(b-a+1)+' 个区块',left:'center'},series:[{data:pieData(a,b)}]});}
pie.setOption({tooltip:{formatter:'{b}: {d}%%'},legend:{orient:'vertical',right:'5%%',top:'20%%'},series:[{type:'pie',radius:'60%%',center:['40%%','55%%'],data:pieData(0,phaseData.length-1),label:{formatter:'{b}'}}]});
line.setOption({title:{text:'SDCC TPS 折线图',left:'center'},tooltip:{trigger:'axis'},xAxis:{type:'category',data:tpsData.map(function(d){return String(d.blockHeight);}),name:'Block Height'},yAxis:{type:'value',name:'TPS'},dataZoom:[{type:'slider',start:0,end:100,bottom:10},{type:'inside',start:0,end:100}],series:[{name:'TPS',type:'line',data:tpsData.map(function(d){return d.tps;}),smooth:true,markLine:{data:[{type:'average',name:'平均值'}]}}]});
line.on('datazoom',function(p){var z=p.batch?p.batch[0]:p;update(z.start===undefined?0:z.start,z.end===undefined?100:z.end);});
window.addEventListener('resize',function(){pie.resize();line.resize();});
</script></body></html>`, phaseBuf.String(), tpsBuf.String())

	if err := os.WriteFile(outputPath, []byte(html), 0o644); err != nil {
		return fmt.Errorf("创建输出文件失败: %w", err)
	}
	return nil
}

// calculateStats 计算统计信息
func calculateStats(data []TPSData) {
	if len(data) == 0 {
		return
	}

	minTPS := data[0].TPS
	maxTPS := data[0].TPS
	sumTPS := 0.0
	minTxs := data[0].TotalTxs
	maxTxs := data[0].TotalTxs

	for _, d := range data {
		if d.TPS < minTPS {
			minTPS = d.TPS
		}
		if d.TPS > maxTPS {
			maxTPS = d.TPS
		}
		sumTPS += d.TPS

		if d.TotalTxs < minTxs {
			minTxs = d.TotalTxs
		}
		if d.TotalTxs > maxTxs {
			maxTxs = d.TotalTxs
		}
	}

	avgTPS := sumTPS / float64(len(data))

	fmt.Println("============================================================")
	fmt.Println("性能统计信息")
	fmt.Println("============================================================")
	fmt.Printf("总块数: %d\n", len(data))
	fmt.Printf("块高度范围: %d - %d\n", data[0].BlockHeight, data[len(data)-1].BlockHeight)
	fmt.Printf("总交易数范围: %d - %d\n", minTxs, maxTxs)
	fmt.Println("\nTPS 统计:")
	fmt.Printf("  最小 TPS: %.2f\n", minTPS)
	fmt.Printf("  最大 TPS: %.2f\n", maxTPS)
	fmt.Printf("  平均 TPS: %.2f\n", avgTPS)
	fmt.Println("============================================================\n")
}

// createLineChart 创建BlockHeight vs TPS折线图
func createLineChart(data []TPSData, schedulerName string) *charts.Line {
	line := charts.NewLine()

	// 设置全局选项
	line.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{
			Title:    fmt.Sprintf("%s调度器性能分析: Block Height vs TPS", schedulerName),
			Subtitle: "区块高度与TPS的关系",
		}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{
			Type:  "slider",
			Start: 0,
			End:   100,
		}),
	)

	// 准备X轴数据（block height）
	xAxis := make([]string, len(data))
	for i, d := range data {
		xAxis[i] = fmt.Sprintf("%d", d.BlockHeight)
	}

	// 准备Y轴数据（TPS）
	tpsItems := make([]opts.LineData, len(data))
	for i, d := range data {
		tpsItems[i] = opts.LineData{Value: d.TPS}
	}

	line.SetXAxis(xAxis).
		AddSeries("TPS", tpsItems).
		SetSeriesOptions(
			charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{
				Name: "平均值",
				Type: "average",
			}),
		)

	return line
}

// createBarChart 创建TPS分布柱状图
func createBarChart(data []TPSData, schedulerName string) *charts.Bar {
	bar := charts.NewBar()

	bar.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{
			Title:    fmt.Sprintf("%s调度器性能分析: TPS趋势", schedulerName),
			Subtitle: "按区块高度显示TPS变化",
		}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{
			Type:  "slider",
			Start: 0,
			End:   100,
		}),
	)

	// 准备X轴数据（block height）
	xAxis := make([]string, len(data))
	for i, d := range data {
		xAxis[i] = fmt.Sprintf("%d", d.BlockHeight)
	}

	// 准备Y轴数据（TPS）
	tpsItems := make([]opts.BarData, len(data))
	for i, d := range data {
		tpsItems[i] = opts.BarData{Value: d.TPS}
	}

	bar.SetXAxis(xAxis).
		AddSeries("TPS", tpsItems)

	return bar
}

// createOcc1DagCostLineChart 创建 CM-EXE DAG 构建耗时折线图
func createOcc1DagCostLineChart(data []DagCostData) *charts.Line {
	line := charts.NewLine()
	line.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{
			Title:    "CM-EXE DAG Building Cost 分析: Block Height vs Cost",
			Subtitle: "区块高度与 DAG 构建耗时(ms) 的关系",
		}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{
			Type:  "slider",
			Start: 0,
			End:   100,
		}),
		charts.WithYAxisOpts(opts.YAxis{
			Name: "DAG Building Cost (ms)",
		}),
	)

	xAxis := make([]string, len(data))
	costItems := make([]opts.LineData, len(data))
	for i, d := range data {
		xAxis[i] = fmt.Sprintf("%d", d.BlockHeight)
		costItems[i] = opts.LineData{Value: d.DagBuildingCostMs}
	}

	line.SetXAxis(xAxis).
		AddSeries("DAG Building Cost(ms)", costItems).
		SetSeriesOptions(
			charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{
				Name: "平均值",
				Type: "average",
			}),
		)

	return line
}

// createPdccMetadataPhase10LineChart 创建 phase10(roundCommitStats) 折线图
func createPdccMetadataPhase10LineChart(data []PdccMetadataData) *charts.Line {
	line := charts.NewLine()
	line.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{
			Title:    "PDCC Metadata: Block Height vs phase10(roundCommitStats)",
			Subtitle: "区块高度与 roundCommitStats 耗时(ms) 的关系",
		}),
		charts.WithTooltipOpts(opts.Tooltip{}),
		charts.WithLegendOpts(opts.Legend{}),
		charts.WithDataZoomOpts(opts.DataZoom{Type: "slider", Start: 0, End: 100}),
		charts.WithYAxisOpts(opts.YAxis{Name: "phase10(roundCommitStats) (ms)"}),
	)

	xAxis := make([]string, len(data))
	items := make([]opts.LineData, len(data))
	for i, d := range data {
		xAxis[i] = fmt.Sprintf("%d", d.BlockHeight)
		items[i] = opts.LineData{Value: d.RoundCommitStatsCostMs}
	}

	line.SetXAxis(xAxis).
		AddSeries("phase10(roundCommitStats)", items).
		SetSeriesOptions(
			charts.WithMarkLineNameTypeItemOpts(opts.MarkLineNameTypeItem{Name: "平均值", Type: "average"}),
		)
	return line
}

func main() {
	// 命令行参数
	schedulerType := flag.String("type", "pdcc", "调度器类型: pdcc, spectrum, cm-exe, cm-exe-dag, cm-rep, reorder, graph, graphAnalysis, aria, ariaAnalysis, ariaCommitRate, blockstm, serial, sdcc, sdccdemo, pdccPieChart, edccPieChart, sdccPieChart, pdccRoundNum, pdccCommitRate, pdccmetadata 或 edccGraphDensity")
	site := flag.String("site", "system.log", "日志文件名，默认 system.log")
	flag.Parse()

	logFile := filepath.Join("..", "build", "release", "chainmaker-v2.3.8-wx-org.chainmaker.org", "log", *site)
	var schedulerName string
	var data []TPSData
	var err error

	// graphAnalysis 单独处理：绘制区块高度与 roundNum、averageCommitRate、totalExecutedTxs 关系图。
	if *schedulerType == "graphAnalysis" {
		fmt.Printf("正在解析 Graph 分析数据: %s\n", logFile)
		graphData, err2 := parseGraphAnalysis(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(graphData) == 0 {
			fmt.Println("警告: 未找到 Graph roundNum、averageCommitRate 或 totalExecutedTxs 数据")
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条 Graph 分析记录\n", len(graphData))
		roundChart, commitRateChart, totalExecutedTxsChart := createSchedulerAnalysisCharts(graphData, "Graph")
		page := components.NewPage()
		page.AddCharts(roundChart, commitRateChart, totalExecutedTxsChart)
		outputPath := filepath.Join("graph_analysis.html")
		f, err3 := os.Create(outputPath)
		if err3 != nil {
			fmt.Printf("创建输出文件失败: %v\n", err3)
			os.Exit(1)
		}
		defer f.Close()
		if err3 = page.Render(f); err3 != nil {
			fmt.Printf("渲染图表失败: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// ariaAnalysis 单独处理：绘制区块高度与 roundNum、averageCommitRate、totalExecutedTxs 关系图。
	if *schedulerType == "ariaAnalysis" {
		fmt.Printf("正在解析 Aria 分析数据: %s\n", logFile)
		ariaData, err2 := parseAriaAnalysis(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(ariaData) == 0 {
			fmt.Println("警告: 未找到 Aria roundNum、averageCommitRate 或 totalExecutedTxs 数据")
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条 Aria 分析记录\n", len(ariaData))
		roundChart, commitRateChart, totalExecutedTxsChart := createSchedulerAnalysisCharts(ariaData, "Aria")
		page := components.NewPage()
		page.AddCharts(roundChart, commitRateChart, totalExecutedTxsChart)
		outputPath := filepath.Join("aria_analysis.html")
		f, err3 := os.Create(outputPath)
		if err3 != nil {
			fmt.Printf("创建输出文件失败: %v\n", err3)
			os.Exit(1)
		}
		defer f.Close()
		if err3 = page.Render(f); err3 != nil {
			fmt.Printf("渲染图表失败: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// pdccRoundNum 单独处理：绘制区块高度与 roundNum 关系图
	if *schedulerType == "pdccRoundNum" {
		fmt.Printf("正在解析 PDCC roundNum 数据: %s\n", logFile)
		roundData, err2 := parsePdccRoundNum(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(roundData) == 0 {
			fmt.Println("警告: 未找到 roundNum 数据")
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条记录\n", len(roundData))
		page := components.NewPage()
		page.AddCharts(createRoundNumLineChart(roundData))
		outputPath := filepath.Join("pdcc_roundnum.html")
		f, err3 := os.Create(outputPath)
		if err3 != nil {
			fmt.Printf("创建输出文件失败: %v\n", err3)
			os.Exit(1)
		}
		defer f.Close()
		if err3 = page.Render(f); err3 != nil {
			fmt.Printf("渲染图表失败: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// pdccCommitRate 单独处理：绘制区块高度与平均提交率关系图
	if *schedulerType == "pdccCommitRate" {
		fmt.Printf("正在解析 PDCC average commit rate 数据: %s\n", logFile)
		commitRateData, err2 := parsePdccCommitRate(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(commitRateData) == 0 {
			fmt.Println("警告: 未找到 PDCC average commit rate 数据")
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条记录\n", len(commitRateData))
		page := components.NewPage()
		page.AddCharts(createPdccCommitRateLineChart(commitRateData))
		outputPath := filepath.Join("pdcc_commit_rate.html")
		f, err3 := os.Create(outputPath)
		if err3 != nil {
			fmt.Printf("创建输出文件失败: %v\n", err3)
			os.Exit(1)
		}
		defer f.Close()
		if err3 = page.Render(f); err3 != nil {
			fmt.Printf("渲染图表失败: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// ariaCommitRate 单独处理：绘制区块高度与平均提交率关系图
	if *schedulerType == "ariaCommitRate" {
		fmt.Printf("正在解析 Aria average commit rate 数据: %s\n", logFile)
		commitRateData, err2 := parseAriaCommitRate(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(commitRateData) == 0 {
			fmt.Println("警告: 未找到 Aria average commit rate 数据")
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条记录\n", len(commitRateData))
		page := components.NewPage()
		page.AddCharts(createAriaCommitRateLineChart(commitRateData))
		outputPath := filepath.Join("aria_commit_rate.html")
		f, err3 := os.Create(outputPath)
		if err3 != nil {
			fmt.Printf("创建输出文件失败: %v\n", err3)
			os.Exit(1)
		}
		defer f.Close()
		if err3 = page.Render(f); err3 != nil {
			fmt.Printf("渲染图表失败: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// pdccPieChart 单独处理：绘制阶段耗时饼图 + TPS折线图，支持滑动区间选择
	if *schedulerType == "pdccPieChart" {
		fmt.Printf("正在解析阶段耗时 (PDCC PieChart): %s\n", logFile)
		phaseData, err2 := parsePdccPhaseTime(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(phaseData) == 0 {
			fmt.Println("警告: 未找到阶段耗时数据")
			os.Exit(1)
		}
		fmt.Printf("正在解析 PDCC TPS 数据: %s\n", logFile)
		tpsData, err3 := parsePdccLogFileTps(logFile)
		if err3 != nil {
			fmt.Printf("错误: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条阶段耗时记录, %d 条TPS记录\n", len(phaseData), len(tpsData))
		outputPath := filepath.Join("piechart.html")
		if err4 := createInteractivePieChartHTML(phaseData, tpsData, outputPath); err4 != nil {
			fmt.Printf("生成HTML失败: %v\n", err4)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// edccPieChart 单独处理：绘制 EDCC(Graph) 5 阶段耗时饼图 + TPS 折线图，支持滑动区间选择
	if *schedulerType == "edccPieChart" {
		fmt.Printf("正在解析阶段耗时 (EDCC PieChart): %s\n", logFile)
		phaseData, err2 := parseEdccPhaseTime(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(phaseData) == 0 {
			fmt.Println("警告: 未找到 EDCC 阶段耗时数据")
			os.Exit(1)
		}
		fmt.Printf("正在解析 EDCC TPS 数据: %s\n", logFile)
		tpsData, err3 := parseGraphLogFile(logFile)
		if err3 != nil {
			fmt.Printf("错误: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条阶段耗时记录, %d 条TPS记录\n", len(phaseData), len(tpsData))
		outputPath := filepath.Join("edcc_piechart.html")
		if err4 := createInteractiveEdccPieChartHTML(phaseData, tpsData, outputPath); err4 != nil {
			fmt.Printf("生成HTML失败: %v\n", err4)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// sdccPieChart 单独处理：绘制 SDCC 四阶段耗时饼图 + TPS 折线图。
	if *schedulerType == "sdccPieChart" {
		fmt.Printf("正在解析阶段耗时 (SDCC PieChart): %s\n", logFile)
		phaseData, err2 := parseSdccPhaseTime(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(phaseData) == 0 {
			fmt.Println("警告: 未找到 SDCC 阶段耗时数据")
			os.Exit(1)
		}
		fmt.Printf("正在解析 SDCC TPS 数据: %s\n", logFile)
		tpsData, err3 := parseSdccLogFile(logFile)
		if err3 != nil {
			fmt.Printf("错误: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条阶段耗时记录, %d 条TPS记录\n", len(phaseData), len(tpsData))
		outputPath := filepath.Join("sdcc_piechart.html")
		if err4 := createInteractiveSdccPieChartHTML(phaseData, tpsData, outputPath); err4 != nil {
			fmt.Printf("生成HTML失败: %v\n", err4)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// cm-exe-dag 单独处理：绘制区块高度与 DAG 构建耗时关系图
	if *schedulerType == "cm-exe-dag" {
		fmt.Printf("正在解析 CM-EXE DAG 构建耗时数据: %s\n", logFile)
		dagData, err2 := parseOcc1DagCostLogFile(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(dagData) == 0 {
			fmt.Println("警告: 未找到 CM-EXE DAG 构建耗时数据")
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条 DAG 构建耗时记录\n", len(dagData))
		page := components.NewPage()
		page.AddCharts(createOcc1DagCostLineChart(dagData))
		outputPath := filepath.Join("cm_exe_dag_building_cost_analysis.html")
		f, err3 := os.Create(outputPath)
		if err3 != nil {
			fmt.Printf("创建输出文件失败: %v\n", err3)
			os.Exit(1)
		}
		defer f.Close()
		if err3 = page.Render(f); err3 != nil {
			fmt.Printf("渲染图表失败: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// edccGraphDensity 单独处理：绘制区块高度与 EDCC 平均图密度关系图
	if *schedulerType == "edccGraphDensity" {
		fmt.Printf("正在解析 EDCC(Graph) 平均图密度数据: %s\n", logFile)
		densityData, err2 := parseGraphDensity(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(densityData) == 0 {
			fmt.Println("警告: 未找到 EDCC 平均图密度数据")
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条 avgDensity 记录\n", len(densityData))
		page := components.NewPage()
		page.AddCharts(createGraphDensityLineChart(densityData))
		outputPath := filepath.Join("edcc_graph_density.html")
		f, err3 := os.Create(outputPath)
		if err3 != nil {
			fmt.Printf("创建输出文件失败: %v\n", err3)
			os.Exit(1)
		}
		defer f.Close()
		if err3 = page.Render(f); err3 != nil {
			fmt.Printf("渲染图表失败: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// pdccmetadata 单独处理：绘制 blockheight vs phase10(roundCommitStats) 折线图
	if *schedulerType == "pdccmetadata" {
		fmt.Printf("正在解析 PDCC metadata (phase10 roundCommitStats): %s\n", logFile)
		metaData, err2 := parsePdccMetadataPhase10(logFile)
		if err2 != nil {
			fmt.Printf("错误: %v\n", err2)
			os.Exit(1)
		}
		if len(metaData) == 0 {
			fmt.Println("警告: 未找到 PDCC metadata 数据 (phase10 roundCommitStats)")
			os.Exit(1)
		}
		fmt.Printf("成功解析 %d 条 phase10(roundCommitStats) 记录\n", len(metaData))
		page := components.NewPage()
		page.AddCharts(createPdccMetadataPhase10LineChart(metaData))
		outputPath := filepath.Join("pdcc_metadata_phase10_roundCommitStats.html")
		f, err3 := os.Create(outputPath)
		if err3 != nil {
			fmt.Printf("创建输出文件失败: %v\n", err3)
			os.Exit(1)
		}
		defer f.Close()
		if err3 = page.Render(f); err3 != nil {
			fmt.Printf("渲染图表失败: %v\n", err3)
			os.Exit(1)
		}
		fmt.Printf("图表已保存至: %s\n", outputPath)
		return
	}

	// 根据调度器类型选择不同的解析函数
	switch *schedulerType {
	case "spectrum":
		schedulerName = "Spectrum"
		fmt.Printf("正在解析日志文件 (Spectrum): %s\n", logFile)
		data, err = parseSpectrumLogFile(logFile)
	case "cm-exe":
		schedulerName = "CM-EXE"
		fmt.Printf("正在解析日志文件 (CM-EXE): %s\n", logFile)
		data, err = parseOcc1LogFile(logFile)
	case "cm-rep":
		schedulerName = "CM-REP"
		fmt.Printf("正在解析日志文件 (CM-REP): %s\n", logFile)
		data, err = parseOcc2LogFile(logFile)
	case "reorder":
		schedulerName = "Reorder"
		fmt.Printf("正在解析日志文件 (Reorder): %s\n", logFile)
		data, err = parseReorderLogFile(logFile)
	case "graph":
		schedulerName = "Graph"
		fmt.Printf("正在解析日志文件 (Graph): %s\n", logFile)
		data, err = parseGraphLogFile(logFile)
	case "aria":
		schedulerName = "Aria"
		fmt.Printf("正在解析日志文件 (Aria): %s\n", logFile)
		data, err = parseAriaLogFile(logFile)
	case "blockstm":
		schedulerName = "BlockSTM"
		fmt.Printf("正在解析日志文件 (BlockSTM): %s\n", logFile)
		data, err = parseBlockSTMLogFile(logFile)
	case "serial":
		schedulerName = "Serial"
		fmt.Printf("正在解析日志文件 (Serial): %s\n", logFile)
		data, err = parseSerialLogFile(logFile)
	case "sdccdemo":
		schedulerName = "SdccDemo"
		fmt.Printf("正在解析日志文件 (SdccDemo): %s\n", logFile)
		data, err = parseSdccDemoLogFile(logFile)
	case "sdcc":
		schedulerName = "SDCC"
		fmt.Printf("正在解析日志文件 (SDCC): %s\n", logFile)
		data, err = parseSdccLogFile(logFile)
	default: // 默认按 PDCC 格式解析（-type pdcc 及未识别类型均走此分支）
		schedulerName = "PDCC"
		fmt.Printf("正在解析日志文件 (PDCC): %s\n", logFile)
		data, err = parsePdccLogFileTps(logFile)
	}

	if err != nil {
		fmt.Printf("错误: %v\n", err)
		os.Exit(1)
	}

	if len(data) == 0 {
		fmt.Println("警告: 未找到TPS数据")
		os.Exit(1)
	}

	fmt.Printf("成功解析 %d 条TPS记录\n\n", len(data))

	// 打印统计信息
	calculateStats(data)

	// 创建图表
	page := components.NewPage()
	page.AddCharts(
		createLineChart(data, schedulerName),
		createBarChart(data, schedulerName),
	)

	// 保存HTML文件
	outputPath := filepath.Join("tps_performance_analysis.html")
	f, err := os.Create(outputPath)
	if err != nil {
		fmt.Printf("创建输出文件失败: %v\n", err)
		os.Exit(1)
	}
	defer f.Close()

	if err := page.Render(f); err != nil {
		fmt.Printf("渲染图表失败: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("图表已保存至: %s\n", outputPath)
	fmt.Println("请在浏览器中打开此HTML文件查看交互式图表")
	fmt.Println("\n分析完成!")
}
