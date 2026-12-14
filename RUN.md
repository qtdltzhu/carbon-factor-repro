# 独立运行说明

以下命令均从含 README.md 的根目录执行。优先使用本机独立目录，避免将运行输出或真实面板提交到 Git。本页所列 Python 入口仅用标准库。另见 [四节点 Besu 部署与链上重跑](besu/README.md)，该流程需额外依赖。建议 Python 3.13、Go 1.26.0；模拟链还需要 solc 0.8.34+commit.80d5c536。可用 `python --version`、`go version` 和 `solc --version` 检查环境。初次编译 Go 代码需要下载模块。模拟链会临时生成较大的逐笔日志，请保证临时目录有足够空间。

## 1　只复算原始观测

```bash
python recalculate.py
```

该命令使用 Python 3.10 及以上版本，勿加 -O。脚本根据记录计算指标，再与 data/paper_targets.json 中单独存放的论文展示值逐组比较。comparison.json 中 expected、actual、passed 对应展示值、复算值和检查结果。failed 应为空列表，figure3 和 figure4 提供作图数据。表 6 和表 10 使用分组记录，表 8 从字段投影重新枚举版号。仅有 value_equal 标记时，无法从原始数值独立检查因子值。对版号和数值的实际合约检查见下一节。

## 2　模拟链换版与治理

```bash
python simulate.py
```

需要 Python 3.12 或以上版本。程序将三份 Solidity 源码标准化为 LF 换行，使用原始源文件名、Shanghai、viaIR 和优化器 200 次设置编译。先与 simulation/creation_sha256.json 中的原始创建字节码指纹核对，然后用 go-ethereum v1.17.1 生成 Go 绑定和临时账户，在本地模拟链上部署。无需运行外部节点、导入钱包或提供私钥。请通过 Python 入口运行，simulation 下的合约测试需要运行时生成的绑定。

- 表 6 分别运行 3 种调度各 5 轮，G0 为实际模拟交易，G1 为半开区间模型。输出数组顺序是重叠状态、检查状态、双候选、配对查询、错误输出。分步模型不等于带锁 Gas 对照合约。
- 表 7 的每行是区块、R0、R3。活动时间固定，测试年份随模拟创世时间调整。同一活动暂停与解除后的 R0 顺序为 2、0、2、0、2。
- 表 8 执行 12 条轨迹和 15 次补充查询，去除 1 次重复控制。以成功批准事件和查询区块的状态枚举版号及因子值，并按轨迹和请求编号核对五种规则的版号。输出应有 15,641 次 R0 一致，额外访问数为 54、4。区块哈希、临时账户和绝对时间随运行改变。
- 若模拟交易池尚未移除已入块交易，驱动仅对“非空待打包区块”错误短暂等待后重试同一时间调整；不会提交额外交易或改变目标活动时间。

## 3　表 9 与表 10

```bash
cd index
go test -mod=readonly -count=1 -v ./...
cd ..
python retention.py
```

TestHistoricalRoots 在两种新库中重建三版轨迹。位置 7、8、9 各出具三份单版证明和一份历史证明，分别对三个根交叉验证。两矩阵均应为 [[4,0,0],[0,4,4],[0,4,4]]。测试还检查端点、状态、相邻调换和删除拒绝记录。TestSyntheticProofs 为保留的独立 32 版精简证明示例。

retention.py 默认执行 P3、4 版的快速测试。全量执行下列命令。

```bash
python retention.py --lengths 4 8 16 32 64 128 200 --traces P1 P2 P3
```

每个配置生成两套历史库和一套仅保留最终根及可达对象的库。冻结坐标使用原始种子、序列、绝对位置和版本数。对 16 版及以上配置，按位置复用已校验的树或只读事务，仍逐份出证及核验。适配 DMT 的额外等价性检查使用独立句柄，避免重入批量读取连接。程序按配置将实际出证、合法核验及变异拒绝数量与 retention.csv 比较。原始数据和模拟环境位于临时目录，结束后仅保留终端输出。

## 4　图 3 和表 11 的新测量

```bash
python offline.py --output ../offline-example
python offline.py --lengths 4 8 16 32 64 128 200 --traces P1 P2 P3 --rounds 10 --output ../offline-full
```

第一条命令运行 P3、32 版、1 对；第二条运行 21 种配置、210 对。输出路径必须是仓库之外的新目录。若只关心表 11，可用 `--lengths 32 200 --traces P3 --rounds 10`。每对在两个独立进程内从空库发布，按轮次和配置交替先后顺序。核对实际写连接为 DELETE、FULL、4096 字节页和单连接。跳过两条邻序列的 12 个预置操作再累计目标发布时间，空间取 VACUUM INTO 后的主库大小。

对 32、200 版配置，再将新建整理库复制到临时目录，分别以 C0、D0、F0、C1 四种方式出证和核验。先预热后正式测量，验证三种 VC-MT 路径生成的证明字节摘要相同。提供真实面板时，还逐侧检查整条根序列的摘要，并对照原测量的根、查询位置、序列、版号、证明字节数及摘要、输出字节数及摘要。

- 每轮 JSON 记录逐操作和逐查询观测。summary.json 记录各侧空间与时间的最小值、中位数和最大值。delta_ms 表示 VC-MT 减适配 DMT。proofs 只汇总末版获批后的正式观测，取 F0、C1 复核表 11。complete.json 仅在所有配置均结束后生成。
- 输出目录会写入可关联源记录的摘要，应留在本地。原始 SQLite 库只在临时目录存在。对新测量不设与旧机器耗时相同的通过条件。
- Windows x64 上使用 32 位 Go 时，发布进程优先构建为 amd64，证明复测使用当前 Go 目标架构，实际架构写入 summary.json。跨机器比较前请记录主机、操作系统、编译器、存储设备及并发负载。

## 5　导入本人取得授权的数据

以上新实验默认使用合成面板，不需要真实因子值。若要核对原始承诺根和证明字节，请先将 data/panel-template.csv 复制到仓库外，再根据 [数据说明](DATA.md) 填入 source_record_id 和 source_factor_value。保留记录顺序。source_record_id 使用 NCSC- 加数据库原始记录编号，作为文本保存完整数字，不能用 Excel 浮点数截断。单位为 kgCO₂/kWh 或 tCO₂/MWh，两者数值相同。value_x1e4 可留空，有值时会核对。不要将填好的表上传。

```bash
python simulate.py --panel ../factors.csv
python retention.py --panel ../factors.csv --lengths 4 8 16 32 64 128 200 --traces P1 P2 P3
python offline.py --panel ../factors.csv --lengths 4 8 16 32 64 128 200 --traces P1 P2 P3 --rounds 10 --output ../panel-results
```

模拟链的补充治理及换版示例使用第 5～7 条。离线序列从第 5 条起循环。不同数据库版本、记录顺序、原始编号或数值均可能造成承诺根不同。发生不一致时保留差异并核对来源，不能替换原始观测或调整参数来消除差异。
