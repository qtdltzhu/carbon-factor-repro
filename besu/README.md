# 四节点 Besu 实验

本目录对应论文第 3.5 节。驱动在同一台 Windows 主机分别创建两条独立的四验证者 QBFT 网络。第一条测量换版、匹配 Gas 和长序列边界，第二条运行正式核算闭环负载。各节点只监听本机回环，使用新密钥、静态对等节点、独立数据目录。不要使用真实账户、钱包或生产网络。

## 部署条件

- 64 位 Windows 11、PowerShell、Python 3.13、Go 1.26.0、JDK 25（含 java、javac、jar）和原生 solc 0.8.34+commit.80d5c536。Go 程序使用 Windows amd64 和高精度计数器，当前不支持用 Linux 或 macOS 直接重跑压测。复算脚本可独立使用。
- 下载 [Besu 26.11.0 官方发行包](https://github.com/besu-eth/besu/releases/tag/26.11.0) 的 besu-26.11.0.zip。程序在解压前校验 SHA-256，预期为 `a3c947c33afc7eb7e1c1688c7122334d6258bfdca0fec64fedbe0d007b5978d1`。首次构建需要联网获取 Go、Python 依赖。
- 参考机器为 Ryzen 7 9700X、32 GB 内存、SSD。每个 JVM 设初始堆 192 MiB、最大堆 768 MiB、ActiveProcessorCount=3。除此之外还需要本地存储、系统缓存与编译空间。运行期间防止休眠，保持交流供电，并避免同时执行其他负载。没有根据这些规格设置性能合格阈值。
- 预检占用本地 RPC 38645–38648、P2P 38403–38406。Gas 链使用 38545–38548 和 38303–38306，链号 2026111503。压测链使用 39545–39548 和 39303–39306，链号 2026111504。端口冲突时先核实已有服务，勿强行关闭其他程序。RPC 不要转发至外部。

## 操作步骤

在仓库根目录打开 PowerShell，按本机实际路径设置 JAVA_HOME、ZIP 和运行目录。BESU_RUN 必须是仓库外尚不存在的本地目录。不要把工作目录放在云同步盘。以下命令须在同一个终端按顺序执行，任一步失败都先查看报错。

```powershell
$env:JAVA_HOME = 'C:\Tools\jdk-25'
$env:BESU_RUN = 'D:\experiments\besu-run-01'
$zip = 'D:\downloads\besu-26.11.0.zip'
python -m venv "$env:TEMP\factor-besu-env"
$python = "$env:TEMP\factor-besu-env\Scripts\python.exe"
& $python -m pip install cryptography pycryptodome
go version
solc --version
& "$env:JAVA_HOME\bin\java.exe" -version
& $python -B -X utf8 besu/prepare.py --zip $zip
& $python -B -X utf8 besu/experiment.py smoke
& $python -B -X utf8 besu/experiment.py gas
& $python -B -X utf8 besu/experiment.py load
```

默认准备的是合成面板。如已合法取得原始面板，在首次 prepare 命令末尾添加 `--panel D:\private\factors.csv`，格式见 [数据说明](../DATA.md)。不要在同一目录反复准备。程序检查每轮新签名者及工作目录，避免误用旧交易。合成面板可用于验证流程，输入不同可能改变计量结果。论文的逐项重测需取得与原实验一致的面板。

prepare 使用真实构造器和本地 EVM 合法调用生成创世预置状态，重新构造两套合约的第 1 至 190 版与各匹配夹具，另生成 200 版 P1 压测序列。原始库、原节点、签名材料均无需提供。长序列由预置程序先筛选候选，再交给独立 Besu 交易验证。请在准备完成后立即执行实验，换版的首个新版本从准备时整点起向后安排 6 小时，不能复用已过期的准备目录。

smoke 在无历史数据的四个节点上检查创世哈希、验证者集合、3 个对等节点、同高度区块与状态根、出块周期及区块上限。检查结束后退出该组 JVM。各阶段的网络状态和关闭记录位于 BESU_RUN 根目录。常规完成会通过已登记的单次标记通知本次 JVM 正常退出。终端异常关闭时，请先检查对应的 *-stops.json、节点 stdout.log 和进程命令行，确认归属后再处理，不要结束其他 Java 进程。

## 核查口径

1. 换版从实际回执取 Gas。第 191～200 版按轮次及版号配对。带锁分步组先对阈值票、关闭交易逐版相加。每轮先取 10 个版本的中位数，再对 5 轮取中位数。记录锁定期间只读结果及关闭交易区块间隔。
2. 匹配包括 7 档长度、3 种深层路径与共享浅层点，按路径、长度、轮和样本编号核对。长序列按 30,000,000 Gas 预算单独运行；匹配成功深度和下一次批准失败是不同指标，回滚须结合跟踪判读。
3. 压测保留原始夹具和部署顺序，执行 B0 六种正式核算配置，排除论文未报告的 READ 和 B2 工作负载。独立预试后按原计划的 B0 相对顺序执行，6 种配置各 5 轮，每轮 100 笔预热、1000 笔正式请求，预热及预试不入表。区块目标周期 2 s，交易声明 2,200,000 Gas，200 ms 轮询回执。节点 1 负责发送与观察回执，节点 2 校验事件和持久化业务记录，节点 3 于测量后复核回执。每轮 P95 取排序第 950 项，每轮吞吐量取成功数除以首笔发起至最后观察回执的时长，最终取 5 轮中位数。
4. 计时与吞吐量会受 JVM、操作系统、硬件和并发环境影响。原始数据复算对照论文展示精度，实际重跑保留观测范围和差异，不能由同机网络推断生产能力。

## 结果与边界

BESU_RUN/comparison 中 gas.json、gas-1805.csv、locked-50.csv、boundary-23.csv、bounds.json 给出原始与重跑的 Gas 记录。load-30.csv、table12.csv、load.json、requests-30000.csv 给出新压测的逐轮和逐配置统计。*-cross.json 记录跨节点复核数量。检查运行状态、错误和原始回执后再使用这些文件。

运行目录内含临时密钥、节点数据库、含值合约状态和逐笔原始请求，仅供本机核验。不得整体上传或共享。停止网络后，应按自身的数据管理要求分别保存核验记录和处理临时密钥。仓库不分发 Besu、JDK 或官方因子值。
