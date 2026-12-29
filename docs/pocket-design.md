# MyGo Pocket 交互设计与开源调研

Pocket 的交付目标是一个 **MyGo 原生插件**。暂存板、收藏夹、提示词、音乐是插件内的四个应用，用户只需启用一次 Pocket。Windows 开发版先接入 MyGo 桌面宿主已有的暂存窗口，尚未接入独立的插件启停。已实现的功能见[暂存板说明](desktop-shelf.md)，下文的设计与调研也包含后续设想。

DSH 提供会话、执行、模型和插件能力。MyGo 负责窗口、原生拖放和会话定位。Pocket 决定摆哪些应用、保留哪些常用项，以及把内容交给某个应用时会发生什么。

## 从一条小栏开始

点标题栏的「Pocket」只出现一条小栏。默认显示四个应用，右侧图钉可切到常用栏。点应用才展开内容，再点当前应用或箭头收起。

| 状态 | 第一眼看到什么 | 一次操作能做什么 |
| --- | --- | --- |
| 所有应用 | 暂存板、收藏夹、提示词、音乐 | 打开应用、重新排序、拖到右侧图钉固定 |
| 常用栏 | 用户挑选并排序的快捷入口 | 播放或暂停一首歌、返回来源会话、使用提示词、启动应用 |
| 拿起内容 | 悬停的入口提示松手的结果 | 暂存、收藏、新建提示词或播放音乐 |
| 应用内 | 小栏和当前应用的内容 | 例如切歌、拖动进度、修改临时歌单 |

两栏共用同一行，分别记住顺序。常用栏有四个位置，允许全部清空。移出常用栏只移除引用。应用图标保留原位，不按点击频率自动重排。

最值得测的是用户有没有必要打开完整窗口。分别让用户听一首熟悉的歌、回到某条消息、在整理常用项后重复上次操作。观察第一次落点、误触、找回路径和是否丢失上下文。量化前不声称效率提升。

## 视觉与交互取舍

开发版沿用 DSH-MyGo 主窗的底色、线性图标与按钮状态。入口只保留图标，悬停或键盘聚焦时提示名称。MyGo 的 Liquid Glass 着色器处理高光和折射，系统合成窗口背后的桌面，无需抓屏。文字和控件绘制在玻璃上层。系统要求减少透明度或使用高对比度时，面板改为实色。启用减少动态效果后，展开和收起直接完成。

- 小栏默认贴在「Pocket」按钮下方，跟随主窗移动。按住左侧六点手柄向下拖成悬浮窗，拖回按钮下方松手即可接回。手柄右键菜单也提供这两项操作。
- 小栏与标题按钮分离时，接触面偏向拖动方向，两侧边缘收为同一条双曲线再消失。靠近时沿相同曲线合拢。形态参考[液桥拉伸实验的图 2](https://pure.mpg.de/rest/items/item_3537220_1/component/file_3537232/content?download=true#page=3)，单侧弧线是界面的造型选择。
- 开始播放时，电平图标铺展成波形，玻璃轮廓随内容伸缩。展开随身听时，缩略图放大为封套，露出的唱片可拨动定位。只保留当前曲目的小尺寸封面和底色图。
- 图标接受内容时提前提示结果。参考 [Apple 拖放指南](https://developer.apple.com/design/human-interface-guidelines/drag-and-drop) 和 [Microsoft Windows 拖放说明](https://learn.microsoft.com/en-us/windows/apps/develop/data/drag-and-drop)。

早期样机的卡片图标和海浪播放器分别参考 [Igor Radivojevic 的卡包](https://liquidglassdesign.com/gallery/qr-code-cards-wallet-app-icon)、[Apple 图标指南](https://developer.apple.com/design/human-interface-guidelines/app-icons) 和 [Yefi Chlara 的播放器](https://liquidglassdesign.com/gallery/audio-player-card-design-liquid-glass-effect)。样机海面照片来自 [Oleg Zarevennyi，Unsplash](https://unsplash.com/photos/waves-crash-and-churn-in-the-vibrant-blue-ocean-v0EUOsOo6s8)。

## 四个应用，四种数据关系

| 应用 | 现有代码和参考 | 下一步验证 |
| --- | --- | --- |
| 暂存板 | [本机存储](../internal/app/shelf_store.go)、[原生传递](../internal/app/shelf_transfer.go) 已区分本机来源和对外数据。可借鉴 [dragon](https://github.com/mwh/dragon) 的逐项取放方式，其 Linux 桌面实现不直接移植。 | 内容快照与原文件引用分开。只在接收区域松开时读取。外部拖出不泄漏工作区与会话标识。 |
| 收藏夹 | [消息定位](../internal/app/shelf_jump.go) 已有工作区、会话、消息匹配及临时高亮，历史最多回查 12 页。[Zulip](https://github.com/zulip/zulip/blob/main/web/src/hash_util.ts#L187) 用消息 ID 定位附近的上下文。 | 保存稳定 ID 与短摘录，段内再记相邻文本。原文变化时退回到消息。原消息不在时保留摘录并说明原因。用户已切走时停止定位。 |
| 提示词 | [现有材料与指令模型](../internal/features/shelf/items.go)、[按目标组合](../internal/app/shelf_targets.go) 和[草稿插入](../internal/app/shelf_composer.go) 已可复用。[LibreChat](https://github.com/LibreChat-AI/LibreChat/blob/main/packages/data-schemas/src/schema/promptGroup.ts) 提供提示词组和生效版本的建模思路。 | 常用栏引用稳定条目。保存版本时保留旧材料，避免历史引用悄悄改写。点用只准备草稿，保留原编辑内容。 |
| 音乐 | [曲库与收藏](../internal/app/pocket_music_store.go) 和[播放队列](../internal/app/pocket_queue.go) 彼此独立。早期调研参考了 [Beep](https://github.com/gopxl/beep) 和[歌单无界](https://github.com/Winnie0408/LocalMusicHelper)。 | 测量首次播放时间、暂停后的内存、折叠时音频连续性以及停止后释放情况。 |

### 从暂存板到草稿

在暂存板依次点选内容，序号就是组合顺序。点标题栏的「已选」可核对和排序。点「选择提示词」后，列表按名称、正文摘要和已保存的材料数展示。点一条提示词，会把它自带的材料和本次选择一起放进当前对话的草稿，保留已有文字。只有你点发送才会发出。

搜索按钮和 Ctrl+F 都能按内容或来源查找。搜索时看不到的已选材料仍然保留。要查看、编辑或固定提示词，可用右键或「更多操作」。拖动材料时，底部会显示可以直接放入的快捷提示词。

### 每日推荐

在「Pocket → 音乐 → 歌单 → 每日推荐」选平台。已登录时直接显示当天推荐，未登录时自动显示二维码。用网易云音乐 App 或手机 QQ 扫码，在手机上确认后即可查看。二维码过期或加载失败时，点「重新获取二维码」。点右上角的刷新按钮可再次读取推荐，平台可能返回同一批歌曲。

「综合」把同一平台的推荐放在一起。网易云音乐有单曲、歌单、专辑、播客和电台，QQ 音乐有单曲、歌单和电台。Pocket 先展示当天的歌曲，再从私人 FM 补充单曲。靠近末尾时自动读取下一批，平台没有更多内容时可以手动刷新。刷新优先展示上一批里没看过的内容。想按平台给出的顺序听当天的推荐，切到「单曲」。

封面从左向右流动。把指针移入内容区，封面会慢慢停下。左右拖动或用滚轮可以快进和回看。点单曲或播客封面直接播放，点歌单、专辑或电台查看内容。移开指针后会接着流动。要一直停住，可选「连接选项 → 暂停流动」。系统开启减少动态效果时，改为手动浏览。

点电台里的单集也能在 Pocket 播放。加载时再点一次可以取消。节目开始后，即使封面已经滑走，也能在底部暂停或拖动进度。平台未提供可用的完整音频时，Pocket 会保留原队列和当前播放，不跳转到外部应用。

浏览、搜索和刷新不会更改播放队列，刷新失败时保留上次成功读取的列表。点歌曲或「播放全部」才会切换队列。实际播放沿用 Pocket 已有的音源和权限规则。

Windows 版使用当前 Windows 用户的凭据保护本机登录状态。重启 MyGo 后，打开每日推荐时会恢复登录。QQ 音乐会在请求推荐时尝试按需续期。网络超时会保留登录状态，平台确认授权失效后再扫码。推荐列表只缓存在播放器内存中。

两个平台的登录状态各自独立。点「连接选项 → 断开当前账号」会清除当前平台保存在本机的登录状态和日推列表，方便切换账号。

候选版随应用内置[网易云音乐](https://github.com/MFC-Creations/NeteaseCloudMusicApi/tree/v4.42.1)和[QQ 音乐](https://github.com/yakult-green-tea/qq-music-api)的社区适配模块，复用随应用提供的 Node 运行环境。它们均为非官方接入，当前仅用于本地开发验证。使用前请核对手机上显示的授权信息。

### 歌单导入与临时队列

在「音乐 → 歌单」里，点「我的歌单」右上角的 + 新建歌单，或点「保存当前队列」。歌单内可以搜歌、拖动排序。右键队列中的歌曲可选「下一首播放」。

曲库支持本机 MP3、WAV 和导出的歌单文件。[导入歌单](desktop-shelf.md#导入歌单)时，文件名去掉扩展名后用作歌单名。粘贴网易云音乐或 QQ 音乐的公开歌单链接会保留原歌单名。再次导入相同平台和歌单 ID 时更新原歌单，当前临时队列保持不变。曲库按曲目标识去重。导入失败时保留原曲库。

打开「音乐」时，Pocket 以只读方式查看本机网易云音乐的普通缓存，自动识别账号。曲库为空且只识别到一个账号时，直接展示该账号的歌单。识别到多个账号时，由用户选择。已有音乐时保留当前播放界面，用户点网易云图标进入。Pocket 以访客身份自动加载公开头像、封面并补充公开歌单，不读取登录凭证。也可以输入个人主页链接或用户 ID 查询公开歌单。

在[网易云歌单列表](desktop-shelf.md#听网易云歌单)中，点封面播放歌单，点歌单名查看曲目，点歌名从该曲开始播放。浏览和播放无需保存。只有用户勾选并点「导入所选」时，Pocket 才把这些歌单写入本机曲库。曲库可保留歌单的公开封面引用，不保存账号头像。

歌单摘要中的首数可能滞后。Pocket 优先使用完整的歌曲 ID 列表和实际排列顺序，按 ID 分批补齐公开曲目信息，再按原序组装歌单。单次请求的批量大小不限制整张歌单的曲目数。这个思路借鉴了 [Listen 1 的网易云歌单读取](https://github.com/listen1/listen1_chrome_extension/blob/master/js/provider/netease.js#L249-L322)和 [YesPlayMusic 的分批加载](https://github.com/qier222/YesPlayMusic/blob/1.x/src/views/playlist.vue#L439-L477)，由 Pocket [用 Go 实现](../internal/app/pocket_sources_online.go)。能否查看歌单、补齐曲目或播放音频，取决于平台向访客开放的权限和资源。

用户主动提交「AI 编排」时，Pocket 通过 DSH 向当前模型发送用户描述、整个曲库的歌名和歌手、当前队列的临时序号。请求不附带音频、文件路径、链接、平台账号、歌曲 ID 或会话内容。[本机校验](../internal/app/pocket_mix.go)拦截空结果、重复或越界序号。失败或等待期间用户已改动队列时，保留当前队列。编排结果只作用于临时歌单。

歌单和收藏保存在本机。播放、预取和可用性检查优先取原曲。网易云单曲缺少完整地址时，Pocket 参考[杰翔音乐源](https://github.com/haonanren118/jiexiang-Music-Source)的 BugPk 接口，用[公开单曲 ID 查询标准音质地址](../internal/app/pocket_cloud_audio.go)。只接受网易云音乐域名下的 MP3，核对曲名、歌手、专辑和网易云提供的完整文件大小。第三方查询失败不会把临时网络故障记成永久缺歌。

如果仍然没有可用音频或导入条目缺少链接，[音源匹配](../internal/app/pocket_match.go)参考 [Listen 1 的自动换源](https://github.com/listen1/listen1_chrome_extension/blob/master/js/loweb.js#L322-L384)，用歌名和歌手查询公开曲库。保留歌名中的版本标记，核对歌手。缺少歌手且同名候选有歧义时不自动选曲。队列、收藏和历史保留原 ID，歌词和封面跟随实际播放的音源。

[网易云官方项目](https://github.com/NetEase/skills) 有登录、歌单与红心偏好能力。[腾讯连连 QQ 音乐接口](https://cloud.tencent.com.cn/document/product/1081/67456) 对应其设备与 H5 面板场景。这些资料不足以确认通用 Windows 桌面分发和播放权限。

### 接入原生端

[桌面歌词](../internal/app/pocket_lyrics.go)使用独立、置顶、透明且可点击穿透的 MyGo 面板，随播放时钟刷新。随身听和托盘共用「无歌词 → 标准滚动歌词 → 沉浸式」切换顺序。标准歌词在屏幕底部滚动。

两种桌面歌词都会在[输入框覆盖的区域](../internal/app/pocket_lyric_shield.go)降低文字、译文、描边和阴影的不透明度，并压暗高光。MyGo 使用自己的输入框布局。其他 Windows 应用使用前台编辑控件的位置，必要时退回到输入光标附近的小块区域。检测不读取输入内容。未向系统提供控件或光标位置的自绘编辑器可能无法识别。

沉浸式歌词会[逐字出现](../internal/app/pocket_lyric_letters.go)。优先使用[网易云 YRC 或本地增强 LRC 的原始时间](../internal/app/pocket_timed_lyrics.go)。一个时标对应多个字时，按该段时间依次展开。只有行时间的歌词按句长和节拍估算。译文跟随原句进度，拖动进度条后直接显示对应时刻的文字。署名整行淡入淡出。

沉浸式歌词根据 [PCM 能量或 MP3 帧增益](../internal/app/pocket_audio_track_windows.go)估计节拍和强弱，调整[位置、字号和进退时长](../internal/app/pocket_verse.go)。节拍不明显时用相邻歌词的时间间隔计算动画速度。在已识别到节奏的乐段，按实际起音之间的相位驱动字词的轻颤、唱片反光和波形。两侧落位、逐字提亮和错峰退场参考了[都市回响](https://github.com/Celine258/idea-from-limbus-company-dancing-lyrics)和[月计风格的桌面浮字项目](https://github.com/GRmaid/dsh-LimBusCompany-dancinglyrics-toast)。每个歌词布局可单独设置位置、字号、不透明度、时差和速度。开启「减少动态效果」时固定位置、直接换句。切换应用、隐藏播放器时继续显示。暂停和歌词留白时隐藏原生窗口，关闭桌面歌词时销毁窗口。

[托盘](../internal/app/official_tray.go)沿用 DSH-MyGo 的现有图标。播放期间关闭 Pocket 只会隐藏窗口。右键菜单可唤出随身听，选「停止音乐」可释放音频设备、预取文件和桌面歌词窗口。退出应用会正常关闭所有窗口。

[队列](../internal/app/pocket_queue.go)在当前曲开播后预取下一首并准备音频索引，后退时复用上一首在线临时文件。停止或退出时清理音频。随机播放向前随机，回退使用本次播放的实际历史。单曲无法播放时按当前顺序继续，每轮每个歌曲 ID 只尝试一次，平台网络故障时停止批量尝试。

[音源检查](../internal/app/pocket_inspect.go)在后台分批读取歌曲信息和音频头，按需匹配其他公开来源。在线结果在 `pocket-availability.json` 中保存稳定歌曲 ID，不保存临时播放地址。本地文件在当前会话内按文件标识、修改时间和长度复核。[播放记录](../internal/app/pocket_session.go)保存在独立的 `pocket-session.json` 中，重新打开时恢复队列和进度，等待用户主动播放。

开发版复用[已有小窗](../internal/app/shelf_window.go)和暂存数据，单独保存常用栏引用与顺序，不搬迁会话。贴在标题栏时向下展开，悬浮时根据屏幕工作区选择展开方向。点左上角返回区域时抽屉沿原小栏位置收起，收起和隐藏不打断播放。

[MyGo 原生插件槽位](../internal/plugins/nativeplugin/slots.go)目前没有直接创建可折叠独立窗口的入口。后续计划由 MyGo 插件入口启停 Pocket，停用时撤销窗口和快捷入口，保留用户数据。共享当前的 DSH 连接，遵守[插件分层](../internal/plugins/README.md)。目前的插件槽位无法让所有官方插件自动提供 Pocket 应用，首轮不需要修改 DSH 插件契约。
