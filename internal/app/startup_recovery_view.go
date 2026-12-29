package app

import "github.com/egoist/mygo/ui"

const mygoDownloadPage = "https://github.com/sakikoTGW/DSH-MyGo.Ver/releases"

func (a *desktop) startupRecoveryView(c *ui.Context, help *startupRecovery) {
	title := localizedText(c, "找不到 DSH 运行时", "DSH runtime not found")
	body := localizedText(c, "完整包已包含 DSH 和 Node.js。解压后选择文件夹，MyGo 会从中启动 DSH。", "The full bundle includes DSH and Node.js. Extract it and choose its folder to start DSH.")
	if help.kind == startupMissingNode {
		title = localizedText(c, "无法启动 Node.js", "Couldn’t start Node.js")
		body = localizedText(c, "已找到 DSH。可以使用完整包自带的 Node.js，或修复本机的 Node.js 后重新检测。", "DSH is installed. Use the Node.js included in the full bundle or repair your local installation and check again.")
	} else if help.kind == startupDownloadFailed {
		title = localizedText(c, "无法下载 DSH 运行时", "Couldn’t download the DSH runtime")
		body = localizedText(c, "请重试下载，或选择已解压的完整包文件夹来启动 DSH。", "Retry the download or choose an extracted bundle to start DSH.")
	}
	width, height := c.Size()
	area := ui.Scroll(c).FillWidth().Grow(1).MinHeight(0)
	area.Children(func() {
		ui.Column(c).FillWidth().MinHeight(max(0, height-80)).Padding(24).Center().Children(func() {
			ui.Column(c).FillWidth().MaxWidth(408).Gap(12).Children(func() {
				brandWordmarkDraw(c, 20)
				appText(c, title).FontSize(21).FontWeight(600).Margin(8, 0, 0).FillWidth().Wrap()
				appText(c, body).FontSize(14).FixedLineHeight(22).FillWidth().Wrap()
				if help.problem != "" && !help.busy {
					appText(c, help.problem).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Danger).FillWidth().Wrap()
				}
				check := localizedText(c, "重新检测", "Check again")
				selectDir := localizedText(c, "选择文件夹", "Choose folder")
				download := help.kind == startupDownloadFailed
				if download {
					check = officialText(c, "重试")
				}
				actions := ui.Row(c).FillWidth().Gap(8).Margin(6, 0, 0).AlignItems(ui.Center)
				if width < 340 {
					actions.Column().AlignItems(ui.Start)
				}
				actions.Children(func() {
					if download {
						if actionCardPrimaryButton(c, check, help.busy).Clicked() {
							a.reconnect()
						}
						if actionCardOutlineButton(c, selectDir, help.busy).Clicked() {
							a.findStartupRuntime(c, help, true)
						}
					} else {
						if actionCardPrimaryButton(c, selectDir, help.busy).Clicked() {
							a.findStartupRuntime(c, help, true)
						}
						if actionCardOutlineButton(c, check, help.busy).Clicked() {
							a.findStartupRuntime(c, help, false)
						}
					}
				})
				if help.busy {
					small(c, localizedText(c, "正在检查运行时…", "Checking the runtime…"))
				} else {
					link := localizedText(c, "前往完整包下载页", "Get the full bundle")
					externalLinkButton(c, link, mygoDownloadPage, func(b ui.Element) ui.Element {
						return b.AlignSelf(ui.Start).Padding(6, 0).TextColor(c.Theme().Accent).FontSize(14)
					}, func(err error) {
						help.problem = localizedText(c, "未能打开下载页，请检查默认浏览器设置。", "Couldn’t open the download page. Check your default browser.")
					})
				}
				// Long transport errors must not push the recovery actions off screen.
				if download && !help.busy && help.problem == "" {
					appText(c, help.notice).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).FillWidth().Wrap()
				}
			})
		})
	})
	ui.Box(c).Height(40).Shrink(0)
}
