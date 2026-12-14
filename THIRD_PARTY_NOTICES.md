# 第三方软件与数据声明

本声明记录实验复算和重跑所用的第三方组件及其许可来源，不为整个仓库授予统一许可。各组件的著作权归各自权利人所有。仓库中 6 份 Solidity 源文件保留各自的 `SPDX-License-Identifier: MIT` 标记，适用范围以具体文件为准。引用论文或仓库不替代相应的许可条件。

## Go 直接依赖

| 模块及实验版本 | 用途 | 上游许可依据 |
|---|---|---|
| [go-ethereum v1.17.1](https://github.com/ethereum/go-ethereum/tree/v1.17.1) | 模拟链、ABI 绑定生成、EVM 状态构造、交易签名与 RPC 客户端 | [上游许可说明](https://github.com/ethereum/go-ethereum/blob/v1.17.1/README.md#license)区分库的 [LGPL v3](https://github.com/ethereum/go-ethereum/blob/v1.17.1/COPYING.LESSER) 与 cmd 程序的 [GPL v3](https://github.com/ethereum/go-ethereum/blob/v1.17.1/COPYING)。本仓库调用库接口，未打包 Geth 可执行文件。 |
| [github.com/ugorji/go/codec v1.3.1](https://pkg.go.dev/github.com/ugorji/go/codec@v1.3.1#section-licenses) | 证明与响应编解码 | MIT，Copyright (c) 2012–2020 Ugorji Nwoke |
| [golang.org/x/sys v0.44.0](https://pkg.go.dev/golang.org/x/sys@v0.44.0#section-licenses) | Windows 高精度计时 | BSD-3-Clause，Copyright 2009 The Go Authors |
| [modernc.org/sqlite v1.53.0](https://pkg.go.dev/modernc.org/sqlite@v1.53.0#section-licenses) | 历史索引与 SQLite 驱动 | BSD-3-Clause，Copyright (c) 2017 The Sqlite Authors。驱动的许可与 [SQLite 核心的公有领域声明](https://sqlite.org/copyright.html)分别适用。 |

依赖版本见 [index/go.mod](index/go.mod)、[simulation/go.mod](simulation/go.mod) 和 [besu/go.mod](besu/go.mod)。相应的 go.sum 用于校验模块内容。下面的清单合并三个 go.mod 中的模块及版本，包括间接依赖。不同操作系统和构建目标实际使用的子集可能不同。

## 外部运行环境

| 组件 | 用途及许可来源 |
|---|---|
| [Hyperledger Besu 26.11.0](https://github.com/besu-eth/besu/releases/tag/26.11.0) | 四节点 QBFT 实验。发行包根目录 LICENSE 为 [Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0)。随包组件保留各自的许可及告知文件。 |
| [Solidity 编译器 0.8.34](https://github.com/argotorg/solidity/blob/v0.8.34/LICENSE.txt) | 编译合约。编译器的 GNU GPL 条款与本仓库合约文件的 SPDX 声明分开列示。 |
| [Go 1.26.0](https://go.dev/LICENSE)、[Python 3.13](https://docs.python.org/3.13/license.html)、JDK 25 | 编译、运行和统计。JDK 请按实际安装的发行商及版本查阅随附许可。 |
| [cryptography 51.0.1](https://cryptography.io/en/latest/license/) | 生成本机临时实验身份。实验环境安装包声明 Apache-2.0 OR BSD-3-Clause。 |
| [PyCryptodome 4.8.0](https://www.pycryptodome.org/src/license) | 计算 Keccak 摘要。实验环境安装包声明 BSD-2-Clause AND Unlicense AND MIT，具体组件见其 LICENSE.rst 及附带声明。 |
| [cffi 2.1.1](https://pypi.org/project/cffi/)、[pycparser 3.12](https://pypi.org/project/pycparser/) | 本次 Python 环境的间接依赖，安装包分别声明 MIT-0 和 BSD-3-Clause。 |

上表的 Python 包版本取自本次实验环境的安装元数据。部署时未固定这些包的版本，实际许可请核对所安装版本的 METADATA 和许可证文件。历史数据复算只需 Python 标准库。

本发布提供项目源码及经过字段筛选的实验记录，不附上述运行时、编译器、第三方模块源码包或节点二进制。若另行分发依赖、编译产物或容器镜像，请逐项核对所用版本、文件头、版权声明、许可全文、NOTICE 及相应源码提供要求。

## 数据来源

- [国家温室气体排放因子数据库第二版](https://data.ncsc.org.cn/factories/index) 为原实验的因子来源。仓库提供空白导入模板，不提供 93 条原始因子值，也不授予第三方数据库转载权。查询与导入见 [DATA.md](DATA.md) 和 [RUN.md](RUN.md)。
- [《2025年中国生态环境统计年报》](https://www.mee.gov.cn/hjzl/sthjzk/sthjtjnb/202612/t20261207_1188957.shtml) 第 49 页第 8.1 节为情景折算的统计来源。仓库不分发年报全文。折算请求率是研究假设下的计算结果。

## Go 模块许可文件索引

下表链接指向指定版本的模块资料，文件名按下载的模块根目录列出，供定位许可原文。还应查阅所用子目录中的单独声明。两个没有根目录许可文件的模块单列出处。

- [holiman/bloomfilter v2.0.3](https://pkg.go.dev/github.com/holiman/bloomfilter/v2@v2.0.3) 的 bloomfilter.go 等文件头载有 MIT 声明及 Barry Allard、Martin Holst Swende 的版权信息。
- ProjectZKM/Ziren 的 zkvm_runtime 子模块在本次下载的模块根目录未见独立许可文件。对应上游提交提供 [MIT](https://github.com/ProjectZKM/Ziren/blob/1fe7b43fc4d6/LICENSE-MIT) 和 [Apache-2.0](https://github.com/ProjectZKM/Ziren/blob/1fe7b43fc4d6/LICENSE-APACHE) 文本。此处记录上游出处，子模块的具体适用范围仍需单独确认。

<details>
<summary>展开查看模块版本、使用目录及许可文件</summary>

| 模块 | 版本 | 使用目录 | 模块内声明文件 |
|---|---|---|---|
| [github.com/DataDog/zstd](https://pkg.go.dev/github.com/DataDog/zstd@v1.4.5#section-licenses) | v1.4.5 | besu, simulation | LICENSE |
| [github.com/Microsoft/go-winio](https://pkg.go.dev/github.com/Microsoft/go-winio@v0.6.2#section-licenses) | v0.6.2 | besu, simulation | LICENSE |
| [github.com/ProjectZKM/Ziren/crates/go-runtime/zkvm_runtime](https://pkg.go.dev/github.com/ProjectZKM/Ziren/crates/go-runtime/zkvm_runtime@v0.0.0-20251001021608-1fe7b43fc4d6#section-licenses) | v0.0.0-20251001021608-1fe7b43fc4d6 | besu, simulation | 见上方说明 |
| [github.com/StackExchange/wmi](https://pkg.go.dev/github.com/StackExchange/wmi@v1.2.1#section-licenses) | v1.2.1 | besu, simulation | LICENSE |
| [github.com/VictoriaMetrics/fastcache](https://pkg.go.dev/github.com/VictoriaMetrics/fastcache@v1.13.0#section-licenses) | v1.13.0 | besu, simulation | LICENSE |
| [github.com/beorn7/perks](https://pkg.go.dev/github.com/beorn7/perks@v1.0.1#section-licenses) | v1.0.1 | besu, simulation | LICENSE |
| [github.com/bits-and-blooms/bitset](https://pkg.go.dev/github.com/bits-and-blooms/bitset@v1.20.0#section-licenses) | v1.20.0 | besu, simulation | LICENSE |
| [github.com/cespare/xxhash/v2](https://pkg.go.dev/github.com/cespare/xxhash/v2@v2.3.0#section-licenses) | v2.3.0 | besu, simulation | LICENSE.txt |
| [github.com/cockroachdb/errors](https://pkg.go.dev/github.com/cockroachdb/errors@v1.11.3#section-licenses) | v1.11.3 | besu, simulation | LICENSE |
| [github.com/cockroachdb/fifo](https://pkg.go.dev/github.com/cockroachdb/fifo@v0.0.0-20240606204812-0bbfbd93a7ce#section-licenses) | v0.0.0-20240606204812-0bbfbd93a7ce | besu, simulation | LICENSE |
| [github.com/cockroachdb/logtags](https://pkg.go.dev/github.com/cockroachdb/logtags@v0.0.0-20230118201751-21c54148d20b#section-licenses) | v0.0.0-20230118201751-21c54148d20b | besu, simulation | LICENSE |
| [github.com/cockroachdb/pebble](https://pkg.go.dev/github.com/cockroachdb/pebble@v1.1.5#section-licenses) | v1.1.5 | besu, simulation | LICENSE |
| [github.com/cockroachdb/redact](https://pkg.go.dev/github.com/cockroachdb/redact@v1.1.5#section-licenses) | v1.1.5 | besu, simulation | LICENSE |
| [github.com/cockroachdb/tokenbucket](https://pkg.go.dev/github.com/cockroachdb/tokenbucket@v0.0.0-20230807174530-cc333fc44b06#section-licenses) | v0.0.0-20230807174530-cc333fc44b06 | besu, simulation | LICENSE |
| [github.com/consensys/gnark-crypto](https://pkg.go.dev/github.com/consensys/gnark-crypto@v0.18.1#section-licenses) | v0.18.1 | besu, simulation | LICENSE |
| [github.com/cpuguy83/go-md2man/v2](https://pkg.go.dev/github.com/cpuguy83/go-md2man/v2@v2.0.5#section-licenses) | v2.0.5 | besu, simulation | LICENSE.md |
| [github.com/crate-crypto/go-eth-kzg](https://pkg.go.dev/github.com/crate-crypto/go-eth-kzg@v1.4.0#section-licenses) | v1.4.0 | besu, simulation | LICENSE |
| [github.com/davecgh/go-spew](https://pkg.go.dev/github.com/davecgh/go-spew@v1.1.1#section-licenses) | v1.1.1 | besu, simulation | LICENSE |
| [github.com/dchest/siphash](https://pkg.go.dev/github.com/dchest/siphash@v1.2.3#section-licenses) | v1.2.3 | besu, simulation | LICENSE |
| [github.com/deckarep/golang-set/v2](https://pkg.go.dev/github.com/deckarep/golang-set/v2@v2.6.0#section-licenses) | v2.6.0 | besu, simulation | LICENSE |
| [github.com/decred/dcrd/dcrec/secp256k1/v4](https://pkg.go.dev/github.com/decred/dcrd/dcrec/secp256k1/v4@v4.0.1#section-licenses) | v4.0.1 | besu, simulation | LICENSE |
| [github.com/dustin/go-humanize](https://pkg.go.dev/github.com/dustin/go-humanize@v1.0.1#section-licenses) | v1.0.1 | index | LICENSE |
| [github.com/emicklei/dot](https://pkg.go.dev/github.com/emicklei/dot@v1.6.2#section-licenses) | v1.6.2 | besu, simulation | LICENSE |
| [github.com/ethereum/c-kzg-4844/v2](https://pkg.go.dev/github.com/ethereum/c-kzg-4844/v2@v2.1.6#section-licenses) | v2.1.6 | besu, simulation | LICENSE |
| [github.com/ethereum/go-bigmodexpfix](https://pkg.go.dev/github.com/ethereum/go-bigmodexpfix@v0.0.0-20250911101455-f9e208c548ab#section-licenses) | v0.0.0-20250911101455-f9e208c548ab | besu, simulation | LICENSE |
| [github.com/ethereum/go-ethereum](https://pkg.go.dev/github.com/ethereum/go-ethereum@v1.17.1#section-licenses) | v1.17.1 | besu, simulation | COPYING, COPYING.LESSER |
| [github.com/ferranbt/fastssz](https://pkg.go.dev/github.com/ferranbt/fastssz@v0.1.4#section-licenses) | v0.1.4 | besu, simulation | LICENSE |
| [github.com/fsnotify/fsnotify](https://pkg.go.dev/github.com/fsnotify/fsnotify@v1.6.0#section-licenses) | v1.6.0 | besu, simulation | LICENSE |
| [github.com/getsentry/sentry-go](https://pkg.go.dev/github.com/getsentry/sentry-go@v0.27.0#section-licenses) | v0.27.0 | besu, simulation | LICENSE |
| [github.com/go-logr/logr](https://pkg.go.dev/github.com/go-logr/logr@v1.4.3#section-licenses) | v1.4.3 | besu, simulation | LICENSE |
| [github.com/go-logr/stdr](https://pkg.go.dev/github.com/go-logr/stdr@v1.2.2#section-licenses) | v1.2.2 | besu, simulation | LICENSE |
| [github.com/go-ole/go-ole](https://pkg.go.dev/github.com/go-ole/go-ole@v1.3.0#section-licenses) | v1.3.0 | besu, simulation | LICENSE |
| [github.com/gofrs/flock](https://pkg.go.dev/github.com/gofrs/flock@v0.12.1#section-licenses) | v0.12.1 | besu, simulation | LICENSE |
| [github.com/gogo/protobuf](https://pkg.go.dev/github.com/gogo/protobuf@v1.3.2#section-licenses) | v1.3.2 | besu, simulation | LICENSE |
| [github.com/golang-jwt/jwt/v4](https://pkg.go.dev/github.com/golang-jwt/jwt/v4@v4.5.2#section-licenses) | v4.5.2 | besu, simulation | LICENSE |
| [github.com/golang/protobuf](https://pkg.go.dev/github.com/golang/protobuf@v1.5.4#section-licenses) | v1.5.4 | besu, simulation | LICENSE |
| [github.com/golang/snappy](https://pkg.go.dev/github.com/golang/snappy@v1.0.0#section-licenses) | v1.0.0 | besu, simulation | LICENSE |
| [github.com/google/uuid](https://pkg.go.dev/github.com/google/uuid@v1.6.0#section-licenses) | v1.6.0 | besu, index, simulation | LICENSE |
| [github.com/gorilla/websocket](https://pkg.go.dev/github.com/gorilla/websocket@v1.4.2#section-licenses) | v1.4.2 | besu, simulation | LICENSE |
| [github.com/grafana/pyroscope-go](https://pkg.go.dev/github.com/grafana/pyroscope-go@v1.2.7#section-licenses) | v1.2.7 | besu, simulation | LICENSE |
| [github.com/grafana/pyroscope-go/godeltaprof](https://pkg.go.dev/github.com/grafana/pyroscope-go/godeltaprof@v0.1.9#section-licenses) | v0.1.9 | besu, simulation | LICENSE |
| [github.com/hashicorp/go-bexpr](https://pkg.go.dev/github.com/hashicorp/go-bexpr@v0.1.10#section-licenses) | v0.1.10 | besu, simulation | LICENSE |
| [github.com/holiman/billy](https://pkg.go.dev/github.com/holiman/billy@v0.0.0-20250707135307-f2f9b9aae7db#section-licenses) | v0.0.0-20250707135307-f2f9b9aae7db | besu, simulation | LICENSE.md |
| [github.com/holiman/bloomfilter/v2](https://pkg.go.dev/github.com/holiman/bloomfilter/v2@v2.0.3#section-licenses) | v2.0.3 | besu, simulation | 见上方说明 |
| [github.com/holiman/uint256](https://pkg.go.dev/github.com/holiman/uint256@v1.3.2#section-licenses) | v1.3.2 | besu, simulation | COPYING |
| [github.com/huin/goupnp](https://pkg.go.dev/github.com/huin/goupnp@v1.3.0#section-licenses) | v1.3.0 | besu, simulation | LICENSE |
| [github.com/jackpal/go-nat-pmp](https://pkg.go.dev/github.com/jackpal/go-nat-pmp@v1.0.2#section-licenses) | v1.0.2 | besu, simulation | LICENSE |
| [github.com/klauspost/compress](https://pkg.go.dev/github.com/klauspost/compress@v1.17.8#section-licenses) | v1.17.8 | besu, simulation | LICENSE |
| [github.com/klauspost/cpuid/v2](https://pkg.go.dev/github.com/klauspost/cpuid/v2@v2.3.0#section-licenses) | v2.3.0 | besu, simulation | LICENSE |
| [github.com/kr/pretty](https://pkg.go.dev/github.com/kr/pretty@v0.3.1#section-licenses) | v0.3.1 | besu, simulation | License |
| [github.com/kr/text](https://pkg.go.dev/github.com/kr/text@v0.2.0#section-licenses) | v0.2.0 | besu, simulation | License |
| [github.com/mattn/go-colorable](https://pkg.go.dev/github.com/mattn/go-colorable@v0.1.13#section-licenses) | v0.1.13 | besu, simulation | LICENSE |
| [github.com/mattn/go-isatty](https://pkg.go.dev/github.com/mattn/go-isatty@v0.0.20#section-licenses) | v0.0.20 | besu, index, simulation | LICENSE |
| [github.com/matttproud/golang_protobuf_extensions](https://pkg.go.dev/github.com/matttproud/golang_protobuf_extensions@v1.0.4#section-licenses) | v1.0.4 | besu, simulation | LICENSE, NOTICE |
| [github.com/minio/sha256-simd](https://pkg.go.dev/github.com/minio/sha256-simd@v1.0.0#section-licenses) | v1.0.0 | besu, simulation | LICENSE |
| [github.com/mitchellh/mapstructure](https://pkg.go.dev/github.com/mitchellh/mapstructure@v1.4.1#section-licenses) | v1.4.1 | besu, simulation | LICENSE |
| [github.com/mitchellh/pointerstructure](https://pkg.go.dev/github.com/mitchellh/pointerstructure@v1.2.0#section-licenses) | v1.2.0 | besu, simulation | LICENSE |
| [github.com/ncruces/go-strftime](https://pkg.go.dev/github.com/ncruces/go-strftime@v1.0.0#section-licenses) | v1.0.0 | index | LICENSE |
| [github.com/pion/dtls/v2](https://pkg.go.dev/github.com/pion/dtls/v2@v2.2.7#section-licenses) | v2.2.7 | besu, simulation | LICENSE |
| [github.com/pion/logging](https://pkg.go.dev/github.com/pion/logging@v0.2.2#section-licenses) | v0.2.2 | besu, simulation | LICENSE |
| [github.com/pion/stun/v2](https://pkg.go.dev/github.com/pion/stun/v2@v2.0.0#section-licenses) | v2.0.0 | besu, simulation | LICENSE |
| [github.com/pion/transport/v2](https://pkg.go.dev/github.com/pion/transport/v2@v2.2.1#section-licenses) | v2.2.1 | besu, simulation | LICENSE |
| [github.com/pion/transport/v3](https://pkg.go.dev/github.com/pion/transport/v3@v3.0.1#section-licenses) | v3.0.1 | besu, simulation | LICENSE |
| [github.com/pkg/errors](https://pkg.go.dev/github.com/pkg/errors@v0.9.1#section-licenses) | v0.9.1 | besu, simulation | LICENSE |
| [github.com/prometheus/client_golang](https://pkg.go.dev/github.com/prometheus/client_golang@v1.15.0#section-licenses) | v1.15.0 | besu, simulation | LICENSE, NOTICE |
| [github.com/prometheus/client_model](https://pkg.go.dev/github.com/prometheus/client_model@v0.3.0#section-licenses) | v0.3.0 | besu, simulation | LICENSE, NOTICE |
| [github.com/prometheus/common](https://pkg.go.dev/github.com/prometheus/common@v0.42.0#section-licenses) | v0.42.0 | besu, simulation | LICENSE, NOTICE |
| [github.com/prometheus/procfs](https://pkg.go.dev/github.com/prometheus/procfs@v0.9.0#section-licenses) | v0.9.0 | besu, simulation | LICENSE, NOTICE |
| [github.com/remyoudompheng/bigfft](https://pkg.go.dev/github.com/remyoudompheng/bigfft@v0.0.0-20230129092748-24d4a6f8daec#section-licenses) | v0.0.0-20230129092748-24d4a6f8daec | index | LICENSE |
| [github.com/rogpeppe/go-internal](https://pkg.go.dev/github.com/rogpeppe/go-internal@v1.14.1#section-licenses) | v1.14.1 | besu, simulation | LICENSE |
| [github.com/rs/cors](https://pkg.go.dev/github.com/rs/cors@v1.7.0#section-licenses) | v1.7.0 | besu, simulation | LICENSE |
| [github.com/russross/blackfriday/v2](https://pkg.go.dev/github.com/russross/blackfriday/v2@v2.1.0#section-licenses) | v2.1.0 | besu, simulation | LICENSE.txt |
| [github.com/shirou/gopsutil](https://pkg.go.dev/github.com/shirou/gopsutil@v3.21.4-0.20210419000835-c7a38de76ee5+incompatible#section-licenses) | v3.21.4-0.20210419000835-c7a38de76ee5+incompatible | besu, simulation | LICENSE |
| [github.com/supranational/blst](https://pkg.go.dev/github.com/supranational/blst@v0.3.16#section-licenses) | v0.3.16 | besu, simulation | LICENSE |
| [github.com/syndtr/goleveldb](https://pkg.go.dev/github.com/syndtr/goleveldb@v1.0.1-0.20210819022825-2ae1ddf74ef7#section-licenses) | v1.0.1-0.20210819022825-2ae1ddf74ef7 | besu, simulation | LICENSE |
| [github.com/tklauser/go-sysconf](https://pkg.go.dev/github.com/tklauser/go-sysconf@v0.3.12#section-licenses) | v0.3.12 | besu, simulation | LICENSE |
| [github.com/tklauser/numcpus](https://pkg.go.dev/github.com/tklauser/numcpus@v0.6.1#section-licenses) | v0.6.1 | besu, simulation | LICENSE |
| [github.com/ugorji/go/codec](https://pkg.go.dev/github.com/ugorji/go/codec@v1.3.1#section-licenses) | v1.3.1 | index | LICENSE |
| [github.com/urfave/cli/v2](https://pkg.go.dev/github.com/urfave/cli/v2@v2.27.5#section-licenses) | v2.27.5 | besu, simulation | LICENSE |
| [github.com/xrash/smetrics](https://pkg.go.dev/github.com/xrash/smetrics@v0.0.0-20240521201337-686a1a2994c1#section-licenses) | v0.0.0-20240521201337-686a1a2994c1 | besu, simulation | LICENSE |
| [go.opentelemetry.io/auto/sdk](https://pkg.go.dev/go.opentelemetry.io/auto/sdk@v1.2.1#section-licenses) | v1.2.1 | besu, simulation | LICENSE |
| [go.opentelemetry.io/otel](https://pkg.go.dev/go.opentelemetry.io/otel@v1.39.0#section-licenses) | v1.39.0 | besu, simulation | LICENSE |
| [go.opentelemetry.io/otel/metric](https://pkg.go.dev/go.opentelemetry.io/otel/metric@v1.39.0#section-licenses) | v1.39.0 | besu, simulation | LICENSE |
| [go.opentelemetry.io/otel/trace](https://pkg.go.dev/go.opentelemetry.io/otel/trace@v1.39.0#section-licenses) | v1.39.0 | besu, simulation | LICENSE |
| [golang.org/x/crypto](https://pkg.go.dev/golang.org/x/crypto@v0.48.0#section-licenses) | v0.48.0 | besu, simulation | LICENSE |
| [golang.org/x/exp](https://pkg.go.dev/golang.org/x/exp@v0.0.0-20230626212559-97b1e661b5df#section-licenses) | v0.0.0-20230626212559-97b1e661b5df | besu, simulation | LICENSE |
| [golang.org/x/net](https://pkg.go.dev/golang.org/x/net@v0.51.0#section-licenses) | v0.51.0 | besu, simulation | LICENSE |
| [golang.org/x/sync](https://pkg.go.dev/golang.org/x/sync@v0.20.0#section-licenses) | v0.20.0 | besu, simulation | LICENSE |
| [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys@v0.44.0#section-licenses) | v0.44.0 | besu, index, simulation | LICENSE |
| [golang.org/x/text](https://pkg.go.dev/golang.org/x/text@v0.34.0#section-licenses) | v0.34.0 | besu, simulation | LICENSE |
| [golang.org/x/time](https://pkg.go.dev/golang.org/x/time@v0.9.0#section-licenses) | v0.9.0 | besu, simulation | LICENSE |
| [google.golang.org/protobuf](https://pkg.go.dev/google.golang.org/protobuf@v1.36.11#section-licenses) | v1.36.11 | besu, simulation | LICENSE |
| [gopkg.in/natefinch/lumberjack.v2](https://pkg.go.dev/gopkg.in/natefinch/lumberjack.v2@v2.2.1#section-licenses) | v2.2.1 | besu, simulation | LICENSE |
| [gopkg.in/yaml.v2](https://pkg.go.dev/gopkg.in/yaml.v2@v2.4.0#section-licenses) | v2.4.0 | besu, simulation | LICENSE, LICENSE.libyaml, NOTICE |
| [modernc.org/libc](https://pkg.go.dev/modernc.org/libc@v1.73.4#section-licenses) | v1.73.4 | index | LICENSE, LICENSE-3RD-PARTY.md |
| [modernc.org/mathutil](https://pkg.go.dev/modernc.org/mathutil@v1.7.1#section-licenses) | v1.7.1 | index | LICENSE |
| [modernc.org/memory](https://pkg.go.dev/modernc.org/memory@v1.11.0#section-licenses) | v1.11.0 | index | LICENSE, LICENSE-GO, LICENSE-LOGO, LICENSE-MMAP-GO |
| [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite@v1.53.0#section-licenses) | v1.53.0 | index | LICENSE |

</details>
