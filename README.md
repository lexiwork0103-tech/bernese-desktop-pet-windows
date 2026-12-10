# 桌面伯恩山

## 下载 Windows 版

- [下载 Windows x64 版](https://github.com/lexiwork0103-tech/bernese-desktop-pet/releases/download/v10.4-windows/BerneseDesktopPet-v10.4-Windows-x64.zip)（Intel 或 AMD 电脑）
- [下载 Windows ARM64 版](https://github.com/lexiwork0103-tech/bernese-desktop-pet/releases/download/v10.4-windows/BerneseDesktopPet-v10.4-Windows-ARM64.zip)（Windows on ARM 电脑）

下载后解压，双击 `BerneseDesktopPet.exe`。

小狗默认正面坐在原地。鼠标靠近时，小狗看向光标，并以尾根为转轴让整根尾巴沿弧线上下摆动。离开小狗 15 秒后，它会随机散步、坐着打哈欠，或原地盘起来睡觉。睡着时会闭眼闭嘴、轻轻呼吸，头旁飘出几个 Z，鼠标靠近就会醒来。散步时会朝可用距离较长的一侧走到屏幕边缘。约一分钟没有互动时，小狗会露出伤心的表情，再互动就会恢复。光标靠近会立刻结束散步。

<img src="Assets/idle-0.png" width="184" alt="正面坐着的伯恩山小狗">

- 左键单击向左走，右键单击向右走。左键双击会眯眼笑着摇屁股，右键双击会眯眼吐舌，沿同一水平线来回奔跑约 5 秒。
- 在小狗头顶快速来回移动光标，它会眯眼、吐舌头并开心摇尾巴。趴在窗口上时会保持趴姿。
- 在坐着的小狗肚子上连续左右滑动光标，它会原地翻肚皮，眯眼吐舌，轻划四爪并摇尾巴。
- 用鼠标左键按住身体拖动时，小狗会切换成四爪自然垂下的姿势。拖到普通窗口上沿附近松手，小狗会趴着慢慢摇尾巴。拖到程序坞边缘附近松手也可以趴下。移动窗口时它会跟着窗口走，关闭或最小化窗口时它会解除吸附。
- 点菜单栏爪印里的「圣诞帽」可开关圣诞帽，每次启动默认不戴。
- 点菜单栏爪印里的「喂狗粮」，鼠标旁会出现食盆。用左键把食盆拖到小狗身上再松开，小狗就会吃。菜单也可以暂停散步、隐藏小狗、让它回到右下角或退出。

## 上传到 GitHub 并生成 Mac 应用

1. 解压源码包，将里面的文件和文件夹上传到 GitHub 仓库根目录。沿用旧仓库时，可直接提交同名文件的更新，原有工作流可以继续使用。
2. 工作流文件必须保留在 `.github/workflows/build-macos.yml`。Mac 的 Finder 可以用 **Command + Shift + .** 显示隐藏文件。使用 GitHub 网页上传时，也可以用 **Add file → Create new file** 创建这个路径，再粘贴解压包里工作流文件的内容。
3. 进入仓库的 **Actions → Build macOS app**，等待构建完成。也可以在该页面为默认分支手动运行工作流。
4. 打开成功的构建，在 **Artifacts** 下载 **BerneseDesktopPet-mac**。解压后会看到应用 ZIP，再解压一次得到 `BerneseDesktopPet.app`。如需供别人下载，可把内层的 `BerneseDesktopPet-mac.zip` 附到 GitHub Release。

## 在 Mac 上构建

需要 macOS 12 或更新版本。安装 Xcode 命令行工具后，在项目目录运行：

```sh
bash build.sh
open dist/BerneseDesktopPet.app
```

脚本会生成兼容 Apple 芯片和 Intel 的通用应用，执行本地临时签名和校验，并创建用于分发的 ZIP。下载的构建没有 Apple Developer ID 签名与公证，macOS 可能拦截首次打开。

交互参考 [WinterIsComing](https://github.com/yike-shi/WINTER_IS_COMING) 的桌面叠层和菜单栏入口。小狗使用原先设计的伯恩山插画，程序为独立的 Swift / AppKit 实现。

## 玩球与拖动

- **自己玩球**。从菜单栏爪印的「玩球」子菜单启动，小狗会交替低头拱球和跑踢。
- **和玩家玩球**。点击彩球，小狗会追过去跳起回球。回球飞在半空中时也可以点击。错过时，球会落地，仍可点击继续玩。点「玩球 → 结束玩球」可以退出两种模式。
- **悬空惯性摆动**。拖起小狗后，身体向鼠标移动的反方向摆。停住时回到正中，放到桌面即恢复待机。拖到支持的窗口或程序坞时会趴住。
- 圣诞帽按新动作逐帧定位，球使用会转动的平涂色块。
