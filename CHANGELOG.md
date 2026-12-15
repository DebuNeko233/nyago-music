# 更新日志

## 0.3.5

### 播放与操作

- 播放进度达到 3 秒后，按一次「上一首」回到本曲开头，再按一次切到上一首。进度不足 3 秒时直接切歌。可在「设置 → 播放」关闭「按『上一首』先回到开头」。向右滑动封面仍可直接切歌。
- 修复部分 WAV 播放时总时长显示为零的问题。重新扫描可补齐本地曲库中缺失的时长，保留已编辑的歌曲信息。
- 断流后遇到网络断开，重新连接并点击重试可从中断位置继续。私人 FM 等待补歌时暂停，收到下一批歌曲后仍保持暂停。
- 修复快速暂停再恢复时漏计收听时间的问题。切换随机模式后按新顺序预取，切歌时取消旧歌词请求。部分流式 MP3 从头播放时无需再等整首下载完成。

### 缓存与下载

- 修复清空缓存或调低限额时误删普通文件的问题，目录名含方括号时不会再误清相邻目录。下载完成时清理缓存也不会打断当前音频的读取。
- 优先使用匹配所选音质的缓存，关闭缓存后停止读写旧副本。连续调整容量、清空和更换目录时，按操作顺序处理，避免显示过期的占用数据。
- 更新音频标签、图片、压缩和网络等依赖。写入歌曲标签时，若无法在磁盘上创建编译缓存，可回退到内存。

### 升级说明

- 从 0.3.2 至 0.3.4 升级可保留设置、播放会话和本地曲库。上一首的新行为默认开启。
- 从 0.3.1 或更早版本升级时，请先退出并卸载旧应用，再手动安装新版并重新登录。请保留用户数据，不要使用重置或 Homebrew 的 `--zap`。
- macOS 正式包使用 ad-hoc 签名，未经 Apple 公证。

## 0.3.4

### 修复与优化

- 修复 macOS 进入或退出全屏时，带长译文的短歌词列表在第一帧跳动的问题。自动跟随会按新窗口宽度定位当前歌词，手动浏览时保留阅读位置。
- 更新 MyGo 框架，改进 PNG 图片缩放解码和窗口布局计算。Windows 在图形设备初始化期间即可显示窗口。

### 升级说明

- 从 0.3.3 升级时保留现有设置、播放会话和本地曲库，无需迁移数据。
- 从 0.3.1 或更早版本升级时，请按 0.3.2 的说明手动安装并重新登录。

## 0.3.3

### 新增

- macOS Dock、Windows 任务栏和支持桌面动作的 Linux 启动器增加播放控制，统一循环、随机、播放/暂停、下一首和上一首的排列；Windows 显示当前播放模式。
- 切换页面及导航前进、后退时恢复列表阅读位置，阅读状态随本次应用运行维护。
- 增加默认开启的纯净歌词开关，隐藏识别到的歌曲标题及制作署名，保留歌词本身和纯音乐提示。

### 修复与优化

- 修复快速连续切歌后持续缓冲的问题，及时取消旧下载，改善无损及更高音质的切换和流式播放。
- 修复 macOS 全屏退出时红绿灯位置跳动，以及全屏切换后的当前歌词偏移和正在播放页闪烁。
- 更新 MyGo 框架，改善 macOS 文字平滑显示并保留现有全屏和图层缓存能力。
- 大封面在原有 64 MiB 缓存预算内保留解码像素，避免预取后首次划入时同步重新解码；小封面的释放策略不变。

### 发行与升级

- 三平台并行构建后统一汇总上传并生成全局 `SHA256SUMS`，避免校验表并发覆盖；正式发行后自动同步 Homebrew cask。
- 从 0.3.2 升级时保留应用标识、数据目录、设置、播放会话及本地曲库，可使用应用内更新或 Homebrew 更新。
- 0.3.1 及更早版本仍需遵循 0.3.2 的包名、应用标识切换说明，手动安装并重新登录；不要清除用户数据或已下载歌曲。
- macOS 使用 ad-hoc 签名，未经过 Apple 公证。

## 0.3.2

### 修复与优化

- 修复歌曲列表小封面切换页面时的闪烁，复用已加载封面及同一图片的 CDN 镜像缓存。
- 修复连续点击上一曲遇到失效歌曲时跳向下一曲的问题，自动跳过时保留用户选择的方向。
- 限制背景图片解码尺寸、并发峰值及共享内存预算，按需加载背景并释放隐藏播放界面的可重建图层，减少内存占用。
- 优化播放会话保存，将完整队列与轻量播放进度分开写入，减少重复复制和磁盘写入。
- 将内部代码整理为功能、界面（View / ViewModel）、App 协调和 utils 四层，收拢缓存、播放会话、字幕与下载标签能力；调试采样和测试入口不进入正式构建。
- 统一 Linux 默认安装目录为 `Nyago Music`，包名改为 `nyago-music`，应用标识改为 `io.github.debuneko233.nyagomusic`。

### 升级说明

- 本版更换包名与应用标识。Windows / Linux 用户请先退出并普通卸载旧版，再手动安装新版，避免新旧身份共用同一安装目录；此次身份切换请勿依赖旧客户端的自动更新。
- macOS 手动安装可替换同名 `Nyago Music.app`；Homebrew 用户先运行 `brew update`，再运行 `brew upgrade --cask --greedy nyago-music`。
- 现有 Nyago Music 设置、播放会话、本地曲库和缓存继续保留，但系统凭据按新应用标识隔离，需要重新登录；文件默认打开方式可能需要重新选择。
- 卸载旧版时不要使用 reset 或 Homebrew `--zap`，无需清除用户数据或已下载歌曲。
- macOS 使用 ad-hoc 签名，未经过 Apple 公证。

## 0.3.1

- 应用名称改为 Nyago Music，数据、缓存及日志使用独立目录；直接使用默认状态，不迁移或删除旧目录。
- 默认歌曲下载目录改为 `~/Music/Nyago Music`，保留自选目录行为。
- Homebrew 增加显式 `--zap` 清理，仅处理 Nyago Music 正式版专用目录，保留旧版、开发版、钥匙串与用户歌曲。

### 升级说明

- macOS 数据目录为 `~/Library/Application Support/Nyago Music`，默认缓存为 `~/Library/Caches/Nyago Music`。
- 本版直接使用新目录，不读取、复制或删除旧目录；旧设置、播放进度、曲库索引和缓存保留原处。
- 应用标识与系统凭据服务暂时保留，因此钥匙串登录可能继续沿用；不清理钥匙串或用户下载歌曲。
- Homebrew 用户运行 `brew update` 后使用 `brew upgrade --cask --greedy nyago-music` 更新。手动安装用户请使用 `Nyago Music.app`，不要继续打开旧包。

## 0.3.0

### 首个独立正式版本

- 以 `DebuNeko233/nyago-music` 的 `main` 为正式开发主线，独立管理版本、安装包、更新签名和字幕运行库资源。
- 整理应用组合、桌面视图、功能模型与底层服务的职责边界，并按被测试功能归位测试代码。
- 新增侧边栏入口开关，在设置中集中管理每日推荐、最近播放、私人 FM、排行榜、播客、本地歌曲和音乐网盘七个入口；隐藏入口不删除数据或禁用功能。
- 保留音乐网盘、本地音频、歌曲下载与标签、歌词、播客字幕等功能，以及架构整理期间合入的播放、缓存、账号和界面修复。
- 重建架构、功能、新增功能、测试、代码规范和文档维护指南，提供贡献说明与统一代理入口。

### 安装与迁移

- 提供 macOS、Windows、Linux 的 amd64 与 arm64 构建；安装和后续更新使用本仓库地址及独立签名密钥。
- 原项目版本及旧预览版请手动安装本版本完成首次迁移，原客户端不会自动切换更新源。
- 保留现有应用名称、标识和数据目录以兼容配置及登录；两个项目的安装不具有相互独立的数据目录。
- macOS 使用 ad-hoc 签名，未经过 Apple 公证；跨平台构建与自动化测试不等同于全部平台的实机验证。

## 0.2.16

### What's Changed
* perf: 缩短 PR 和 fork 预检的 CI 耗时 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/177
* fix: 修复窗口还原后歌词回退顶部 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/178
* perf: 缩短 Full UI Race 的执行时间 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/179
* feat: 支持音乐网盘浏览播放并统一音频格式处理 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/181
* feat: 支持歌曲下载、内嵌封面与双语歌词 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/182
* fix: 为系统钥匙串缺失提供登录设置指引 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/185
* fix: 显示 Wayland 全局快捷键绑定结果 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/186
* fix(linux): hide lyrics menu and keep unlock hit area live by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/189


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.15...v0.2.16

## 0.2.15

### What's Changed
* fix: 预加载未命中缓存时延后下载音频 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/96
* ui: 移除侧栏重复的「正在播放」卡片 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/98
* feat: support local WAV, Ogg and AAC audio by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/100
* fix: 修复本地歌曲在待播清单中的右键菜单与重复入队 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/101
* perf: 保留歌单列表并自动同步歌曲变更 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/102
* fix: 修复缓存可靠性问题 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/107
* fix: 独立回滚并发歌单移除 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/111
* fix: 保留切换播客时的字幕进度 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/112
* fix: 丢弃过期的扫码登录确认 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/113
* fix: handle incomplete HE-AAC tail packets by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/105
* fix: destroy HE-AAC codecs when closing M4A streams by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/115
* perf: reuse playback report Zstd encoder by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/117
* perf: 缓存转写重采样的滤波系数 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/119
* fix: 避免音量写入和曲库更新阻塞 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/129
* fix: 修复搜索建议竞态与最近播放加载 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/130
* fix: 处理配置保存与发布状态错误 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/131
* fix: 修复播客恢复与队列来源上报 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/132
* perf: 复用 ADTS PCM 输出缓冲 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/137
* perf: 避免未使用的频谱分析与初始化 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/136
* test: 检查界面输入动作和切换结果 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/144
* fix: 反馈退出登录凭据清除失败 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/145
* test: 检查旧目录迁移样本准备结果 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/146
* fix: 提示 FM 偏好提交失败 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/147
* fix: 将歌手动态纳入通用恢复 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/148
* fix: 释放 ADTS 打开失败时的解码器 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/149
* refactor: 复用官方榜单网格 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/153
* refactor: 复用 FAAD2 解码器初始化 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/154
* refactor: 共用逐字歌词裁剪计算 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/155
* refactor: 移除旧名称目录迁移 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/157
* 修复搜索建议、最近播放和登录提示回归 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/158
* 修复旧账号重命名失败污染新账号 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/159
* 修复桌面歌词副屏位置被钳回主屏 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/160
* fix: 保留 Sherpa 子集打包的其他平台清单 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/161
* Fix WAV extensible 24-bit PCM amplitude by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/162
* fix: isolate playlist deletion callbacks by account by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/164
* refactor: 清理闲置入口和旧测试包装 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/165
* refactor: 移除旧缓存布局和设置兼容 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/167
* test: 整理共用夹具与音频测试装配 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/169
* perf: 合并连续设置变更的磁盘写入 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/172
* fix: 切到已缓存歌曲时不再闪现缓冲提示 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/173
* perf: 优化音频读取、歌单动画与歌词渲染 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/174
* ui: 统一律动和选歌封面的切歌动画 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/175


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.14...v0.2.15


## 0.2.14

### What's Changed
* fix: persist left desktop lyric alignment by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/93
* fix: register Windows audio associations after updates by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/94
* fix: 为循环按钮显示启用高亮 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/95


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.13...v0.2.14

## 0.2.13

### What's Changed
* 修复正在播放页鼠标静止后的控件渐隐 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/82
* feat: 为正在播放页加入实时频谱 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/83
* feat: 增加 UI 和播放页歌词字体设置 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/84
* chore: 升级 MyGo 到 v0.10.0 并自动限制搜索建议弹层高度 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/85
* fix: 下一首预加载优先使用本地歌曲缓存 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/86
* feat: 支持查看歌手和专辑简介全文 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/88
* feat: 支持本地歌曲和音乐文件夹 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/89
* feat: 扩展简介全文弹窗到其他页面 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/90
* fix: 减少返回页面时的封面闪烁 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/91
* fix: align desktop instrumental notices by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/92


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.12...v0.2.13

## 0.2.12

### What's Changed
* fix: macOS 设置始终以普通窗口打开 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/72
* feat: 分开设置主页面和播放页背景透明度 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/71
* fix: 封面刷新时保留旧图直到新图解码完成 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/70
* fix: 修复正在播放页时间未逐秒更新 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/74
* feat: 沉浸式歌词与播放页滚动优化 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/69
* fix: 避免封面反复请求和可见封面闪烁 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/75
* feat: 桌面歌词支持逐字高亮 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/76
* feat: 支持桌面歌词水平对齐设置 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/77
* chore(deps): bump github.com/cloudflare/circl from 1.6.2 to 1.6.3 by @dependabot[bot] in https://github.com/zhangnjsd/mygo-music/pull/78
* perf: preload backdrop images before first paint by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/79
* fix: keep instrumental notices on one line in narrow windows by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/80
* chore: upgrade MyGo to v0.9.2 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/81

### New Contributors
* @dependabot[bot] made their first contribution in https://github.com/zhangnjsd/mygo-music/pull/78

**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.11...v0.2.12

## 0.2.11

### What's Changed
* fix: 修复最小化正在播放窗口时崩溃 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/65
* test: 删除实现耦合和脆弱文案测试 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/66
* fix: 跳过已下线的歌曲 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/68


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.10...v0.2.11

## 0.2.10

**此版本有问题，不要更新！**

### What's Changed
* chore: 切回官方 MyGo，避免封面刷新时闪回占位图 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/60
* 更新 Go 至 1.27.4 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/61
* fix: 播放栏封面切换加入淡化过渡 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/62
* perf: 优化歌词滚动与播客字幕渲染性能 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/63
* 修复了若干问题


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.9...v0.2.10

## 0.2.9

### What's Changed
* perf:限制歌单和封面内存占用，后台保存播放进度 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/56
* fix: 修复 FLAC 末尾解码重试 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/57
* fix: 修复喜欢歌曲被服务器撤回 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/53


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.8...v0.2.9

## 0.2.8

### What's Changed
* fix: 修复 Toast 深浅主题配色 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/43
* fix: 修复 Windows 网页打开歌曲提示不支持链接 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/44
* feat: 修复歌单只加载前 1000 首的问题 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/47
* perf: 降低播放与绘制开销，优化律动及连续切歌 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/49
* feat: 搜索建议支持查找并播放当前歌单歌曲 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/50
* feat: 记录播放曲目、播放时长与结束原因 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/48
* test: 修正封面缓存测试的线程模型 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/51


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.7...v0.2.8

## 0.2.7

### What's Changed
* fix: 调整正在播放页的自适应布局与控件状态 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/33
* fix: 将可完整显示的短歌词垂直居中 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/34
* feat(album): list the albums the listener saved, and save them by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/36
* 修复快捷键复原图标显示缺陷 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/38
* feat(recent): 同步歌曲、声音、歌单、专辑和播客的最近播放记录 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/39
* feat: 支持网易云协议唤起和搜索框打开分享链接 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/40
* style: 将搜索框占位文案精简为“搜索/链接” by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/41


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.6...v0.2.7

## 0.2.6

### What's Changed
* perf(cache): 为页面、封面与背景图加内存上限 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/25
* fix(player): 截断的下载不再让 FLAC 寻址空转 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/28
* feat: 应用内音量关联系统音量合成器 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/29
* fix: 点击播放栏气泡按钮直接打开评论区 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/30
* fix: 模型未就绪时关闭并禁用播客字幕开关 by @DebuNeko233 in https://github.com/zhangnjsd/mygo-music/pull/31
* feat: 应用内 / 外快捷键绑定 by @zhangnjsd in https://github.com/zhangnjsd/mygo-music/pull/32


**Full Changelog**: https://github.com/zhangnjsd/mygo-music/compare/v0.2.5...v0.2.6

## 0.2.5

- 支持离线浏览，断网后仍可打开已缓存的歌单与专辑，恢复联网后自动加载
- 统一缓存目录并自动迁移旧缓存，封面图片改为本地缓存复用
- 新增网络状态监测，断网时显示紧凑的重新连接控件
- 优化磁盘缓存索引，减少重复扫描目录
- 修复断网时资源一直加载中、离线预加载失败后无法恢复的问题

## 0.2.4

- 随机播放整个歌单或每日推荐时，从随机歌曲开始，不再总是固定第一首
- 统一日文歌词中的汉字与假名字形，并适配桌面歌词显示
- 限制长音频频谱的内存占用，修复未知时长音频的频谱显示
- 回到前台或重新打开歌单时，刷新歌单内容与喜欢状态
- 设置页新增分类导航与搜索，修复高窗口下歌词的布局和定位
- 歌单新增「定位当前播放歌曲」悬浮按钮，方便快速回到正在播放的歌曲
- 优化音量滚轮操作，统一为每次调整 10%，触控板连续滚动也更稳定
- 加强网易云风控错误处理，避免过度重试

## 0.2.3

- 升级 MyGo 至 v0.8.1，并适配导航链接测试
- 修复播放页默认渐变背景的色带问题，关闭烟雾效果后不再进行多余重绘
- 修复歌曲预加载失败后的恢复问题，改进无长度响应的下载与失败进度显示
- 遇到 -460 风控错误时延长重试间隔，预加载在当前歌曲播放期间持续重试

## 0.2.2

- 主页背景图现在重启后还在：窗口建好之前读好的图片不再被丢掉
- 启动时恢复登录最多重试三次：网络抖一下不再把你当成未登录，会话也不会被误删；实在连不上会提示，而不是悄悄退出登录
- 播放更稳：上一首的下载不会盖到下一首头上，随机跳歌的问题修掉了
- 切换缓存目录时预加载不再冲突
- 语音识别：采样率异常不再卡死，模型文件损坏会被发现而不是当作已装好
- 点赞、建歌单、首页加载等回调会核对账号：切换账号后旧请求不会写乱新账号的页面
- 配置损坏时回退默认值，音量、歌词字号等数值都会收在有效范围内
- 歌词时间戳校验，异常歌词不再导致闪退
- 缓存清理不再漏掉 Windows 重命名失败时留下的文件
- macOS 构建不再需要 Apple 开发者账号（PR #4、#5）

## 0.2.1

- 桌面歌词支持文字描边：设置中可调整描边厚度（0-2.5 像素）与颜色，让歌词在任何背景上都清晰可读
- 修复桌面歌词调整大小时窗口乱跳的问题：改用 Windows 原生窗口管理器处理边缘调整
- 修复桌面歌词边缘 hover 时不显示灰色背景的问题
- 修复播放失败时的处理：区分「歌曲不可用」（VIP/付费，跳过）与「下载失败」（网络问题，重试），不再一律跳过
- 修复缓存清理时误删新下载文件的问题（Windows/Linux）
- 修复 MP3/FLAC 解码器错误被误认为播放结束的问题
- 改进桌面歌词窗口边界计算，拖动调整大小更稳定

## 0.2.0

- 提前取回下一首：当前这首收完，下一首就在后台下载到缓存里，切歌时直接开始，不再等它加载
- 加载失败的歌不再被跳过：除了需要 VIP 或购买的（仍然跳过），地址过期、连接中断、超时都会重试两次；仍失败时停在这首歌上并说明原因，不再悄悄换下一首
- 下载被中断不再当作歌曲结束：从断开的地方接着播，而不是直接跳到下一首
- 15 秒收不到任何数据就放弃这次下载，重新取一次地址，不再无限等待
- 应用改为在 zhangnjsd/mygo-music 发布：安装、检查更新与语音库下载都指向这里
- 只支持网易云音乐，不考虑加入其它平台作为音源

## 0.1.24

- 回到刚才看过的页面、首页的卡片或刘海，封面直接显示，不再重新加载，隔多久都一样
- 封面缓存最多占用 64 MB 内存，超出时先丢掉最久没看的那些

## 0.1.23

- 搜索新增「歌单」，找到的歌单以封面卡片显示，写着歌曲数与创建者，点开即是这个歌单
- 在其他页面停留较久后回到正在播放，封面不再重新加载并淡入

## 0.1.22

- 正在播放的封面与上方标签留出间距，封面、歌名、进度条与标签左侧对齐

## 0.1.21

- 正在播放的标签在各个页面固定在同一位置，切换歌词、律动、选歌时不再跳动，评论数变化也不会挪动其他标签
- 大屏或窗口最大化时，正在播放的歌词页居中显示
- 「选歌」中封面与上方标签留出间距，封面墙顶部的模糊过渡更短
- 刘海处的问候在指针停留时保持不动，其中的「开启」可以点击

## 0.1.20

- 正在播放新增「选歌」：待播清单里的歌以封面墙铺开，可拖动、甩动或用触控板滑动浏览，播放时每排封面随音乐左右摆动，点封面即播放这首歌
- 正在播放可用 ⌘1 到 ⌘5 按顺序切换标签（歌词、律动、待播清单、选歌、评论）；播客节目也可按标签顺序切换
- 歌单的每首歌旁显示专辑封面
- 窗口离开一段时间后再回来，页面上的封面不再全部重新加载、闪烁

## 0.1.19

- 安全修复：歌曲缓存只会写入缓存文件夹内，不再因接口返回的异常音质名把文件写到别处
- 接口返回的歌曲大小异常时，不再预先占用过多内存

## 0.1.18

- 正在播放的「律动」新增两种歌词效果「云阶」和「倾诉」，在标签旁的「律动效果」中切换：云阶把一句歌词错落地分成几行依次弹出，倾诉把一句拆成几行大字，唱到的字逐渐放大
- 「律动效果」新增「火花」：每个字唱到时迸出火花，任意效果下都可开启
- 拖动窗口顶栏移动窗口时，窗口不再抖动

## 0.1.17

- 播客字幕：节目播放完后再下载语音识别模型，会从头转写整期节目，不再提示没有识别到语音
- 切换节目或刚开始播放时，「字幕」显示「正在识别…」，不再显示上一期的字幕、「这期节目没有识别到语音」或「字幕生成失败」
- 点「上一首」直接播放上一首歌，不再先回到当前歌曲的开头
- 加载下一首歌时，正在播放的界面不再因音质标签消失而晃动

## 0.1.16

- 播客字幕：在设置中下载语音识别模型后，节目会在本机边播边转写，在正在播放的「字幕」中像歌词一样滚动，点一句即可跳到那里；音频不会上传
- 侧边栏新增「播客」：订阅的播客、网易云推荐和热门播客，点击卡片打开播客，点封面上的按钮播放最新一期
- 可以给节目点赞、查看节目评论，也可以给评论点赞 (#23)
- 「我的主页」显示订阅的播客和关注的歌手

## 0.1.15

- 自动更新后重新打开应用时，Dock 不再多出一个图标：新版本会在旧版本退出后才替换，沿用固定在 Dock 中的图标
- 歌手页的「关注」按钮可以正常关注，不再提示操作失败

## 0.1.14

- 搜索专辑、歌手、用户和播客，并打开它们的页面 (#9)
- 点击歌手的名字打开歌手页 (#21)
- 菜单栏和通知区域新增托盘图标，图标为唱片和唱臂 (#19)
- 有窗口打开时显示 Dock 图标，可以用 Command-Tab 切换到主窗口或设置窗口
- 账号菜单新增「我的主页」
- 节目的主播和播客链接到播客页面，取代「查看播客」按钮
- 从正在播放打开歌手、专辑或播客页面时，正在播放会关闭
- 每天 6:00（北京时间）网易云更新推荐后，首页会重新加载，每日推荐不再停留在前一天
- 会员的 VIP 歌曲可以正常播放，不再被误标为已下架 (#11)
- 新建歌单按钮改为圆角方形，与「我的歌单」标题等高
- Windows 11 在标题栏显示强调色时，主窗口顶部不再出现色条
- 最低支持的系统改为 macOS 13

## 0.1.13

- 刘海播放器及其设置仅在 macOS 上提供：在 Windows 上它会以黑框挂在屏幕顶部
