# PDCC: Deterministic Concurrency Control Without Prior Knowledge of Transaction Read-Write Sets

**PDCC** is a deterministic concurrency control protocol designed to enable efficient and deterministic transaction execution without requiring prior knowledge of transaction read/write sets.

PDCC is implemented in [ChainMaker](https://git.chainmaker.org.cn/chainmaker/chainmaker-go/-/tree/v2.3.8), an open-source blockchain platform.
This repository provides the implementation of PDCC and the experimental infrastructure used to reproduce the results presented in the paper.

The PDCC implementation is located at:
```text
module/core/common/scheduler/deterministic/pdcc/
```
The Aria baseline implementation is located at:
```text
module/core/common/scheduler/deterministic/Aria/
```

The following instructions describe how to build ChainMaker with PDCC/Aria and reproduce the experimental results presented in the paper.

# Guidelines
## Build (Vendor)
This repository vendors its Go dependencies under `vendor/` for reproducible/offline builds.
```bash
make chainmaker-vendor
```
The binary will be generated at `bin/chainmaker`.

## Start Chainmaker
### 1. Build executable binaries
```bash
cd PDCC/
make chainmaker-vendor
cp bin/chainmaker build/release/chainmaker-v2.3.8-wx-org.chainmaker.org/bin/
```
### 2. Modify configuration
```bash
cd PDCC/
vim build/release/chainmaker-v2.3.8-wx-org.chainmaker.org/config/wx-org.chainmaker.org/chainconfig/bc1.yml
```
When modifying the execution mechanism of ChainMaker, please locate the `scheduler` field in the `bc1.yml` configuration file.

Choose any of the following protocols based on your requirements. When modifying, ensure that you only change the `process_type` and `algorithm_type` parameters. Keep all other settings unchanged.
#### 2.1 PDCC Protocol
To run ChainMaker with the PDCC Protocol, use the following configuration:
```yaml
scheduler:
  process_type: 1
  algorithm_type: 3
  batch_size: 160  # set batch size for PDCC
  disable_re_validation_for_pdcc: false # disable re-validation mechanism of PDCC, true or false
```
#### 2.2 Aria Protocol
To run ChainMaker with the Aria Protocol, use the following configuration:
```yaml
scheduler:
  process_type: 1
  algorithm_type: 6
  batch_size: 160 # set batch size for Aria
  disable_re_ordering_for_aria: false # disable deterministic reordering mechanism for Aria, true or false
```
#### 2.3 ChainMaker
To run native non-deterministic concurrency control protocols of ChainMaker, use the following configuration:
```yaml
scheduler:
  process_type: 0
  algorithm_type: 0
```

#### 2.4 Serial
To run ChainMaker with the serial execution, use the following configuration:
```yaml
scheduler:
  process_type: 1
  algorithm_type: 1
```
### 3. Run Chainmaker
Once you have selected your configuration, you can start the ChainMaker node.
```bash
 cd PDCC/scripts/
./cluster_quick_start.sh normal
```
Check whether the process exists.
```bash
ps -ef|grep chainmaker | grep -v grep
```
Check whether the port is listening.
```bash
netstat -lptn | grep 1230
```
### 4. Send transaction workloads to conduct pressure testing.
The program for clients to send transactions is available at:
https://anonymous.4open.science/r/sdk-go-client/README.md

**Note**
During the test, you can monitor the real-time status of ChainMaker by running the following command to track the TPS (Transactions Per Second):
```bash
cd PDCC/
tail -f build/release/chainmaker-v2.3.8-wx-org.chainmaker.org/log/system.log | grep -i tps
```
### 5. Performance Statistics
After the benchmark completes, you can use the analysis tools provided by the authors.

**Quick Start**
```bash
cd PDCC/tools/
go run analyze_tps.go -type XXX
```
Supported `-type` values:
- `pdcc`: parse PDCC TPS, output line chart 
- `pdccPieChart`: parse PDCC 7-phase latency, and output an HTML with a “range-linked pie chart”
- `pdccRoundNum`: parse PDCC blockheight vs roundNum, and output a line chart
- `pdccCommitRate`: parse PDCC's average commit rate, output line chart
- `aria`: parse Aria TPS, output line chart
- `ariaCommitRate`: parse Aria's average commit rate, output line chart
- `cm-exe`: parse CM-Exe TPS, output line chart 
- `cm-rep`: parse CM-Rep TPS, output line chart (note that the execution layer latency of ChainMaker is the sum of both cm-exe and cm-rep)
- `serial`: parse Serial TPS, output line chart

After that, please open the generated HTML file in your browser to view the interactive charts.

**Note:** If you wish to conduct the next test case(e.g., a different skew or a different workload), it is recommended to restart the chain before proceeding, as follows:
```bash
cd PDCC/scripts
./cluster_quick_stop.sh clean
./cluster_quick_start.sh normal
## Then you can send the next test case using sdk-go-client.
```

**Note:** This open-source version of ChainMaker does not currently support hot-swapping of concurrency control protocols. If you wish to switch the concurrency control protocol, you must first execute the following command to stop the chain, and then return to **Step 2: Modify configuration**.
```bash
cd PDCC/scripts
./cluster_quick_stop.sh clean
```

### 6. Stop Chainmaker and Clean Up
Once the testing is complete, use the following commands to stop ChainMaker and clean up relevant data and log files.
```bash
cd PDCC/scripts
./cluster_quick_stop.sh clean
```
# Security Note
This repository contains private keys/certificates under `config/` for development/testing environments. Do **NOT** use them in production.
