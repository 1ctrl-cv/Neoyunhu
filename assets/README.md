# assets

## icon.png —— Windows 应用图标源图

放在这里的 `icon.png` 是 Windows 可执行文件（`.exe`）的应用图标源文件。要求：

- **格式**：PNG，必须能正常解码；
- **形状**：**正方形**（程序会先居中裁成正方形，但裁掉内容不好看）；
- **尺寸**：推荐 **1024×1024** 或 **512×512**，最小 **256×256**；
- **背景**：推荐**透明背景**；不要带白色/黑色底，Explorer、任务栏会按图标自身形状显示；
- **内容**：主体尽量居中、边缘留一点空白，保证缩到 16×16 / 32×32 时仍然可辨认。

## 重新生成图标资源

替换 `icon.png` 后，在仓库根目录执行：

```powershell
go generate ./...        # 等价于 go run ./tools/winicon
```

会重新生成并需要一起提交的文件：

| 文件 | 说明 |
| --- | --- |
| `assets/icon.ico` | 多尺寸（16/24/32/48/64/128/256）ICO，供其它打包工具使用 |
| `rsrc_windows_386.syso` | 386 版 Windows 的资源对象，Go 链接器会自动嵌入 |
| `rsrc_windows_amd64.syso` | amd64 版（常见 64 位 Windows） |
| `rsrc_windows_arm64.syso` | arm64 版（Windows on ARM） |

`.syso` 文件必须放在仓库根目录（`main` 包所在目录）；文件名里的 `_windows_GOARCH` 后缀让 Go 只在对应 Windows 目标构建时链接它们，Linux / macOS 构建会自动忽略。

图标生成工具是纯标准库实现（`tools/winicon`，COFF/.rsrc 写入部分来自 MIT 许可的 [akavel/rsrc](https://github.com/akavel/rsrc)，见 `tools/winicon/internal/LICENSE-rsrc.txt`），可离线重复生成。
