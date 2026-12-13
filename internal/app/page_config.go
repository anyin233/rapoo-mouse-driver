package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/anyin233/rapoo-mouse-driver/internal/device"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// configExists reports whether configuration i holds settings: the first
// always does, the others once created (named).
func configExists(i int, names [proto.NumConfigs]string) bool {
	return i == 0 || names[i] != ""
}

// validName checks a configuration's name.
//
// Returns: "" when it fits, else why not.
func validName(n string) string {
	n = strings.TrimSpace(n)
	switch {
	case n == "":
		return "名称不能为空"
	case len(n) > proto.ConfigNameLen:
		return fmt.Sprintf("名称最多 %d 字节（约 %d 个汉字）", proto.ConfigNameLen, proto.ConfigNameLen/3)
	case !utf8.ValidString(n):
		return "名称含无效字符"
	}
	return ""
}

// configPage manages the eight configurations and snapshots.
func (a *App) configPage() {
	naming := ui.NewSignal(false)
	nameIdx := ui.NewSignal(0)
	creating := ui.NewSignal(false)
	draft := ui.NewSignal("")
	deleting := ui.NewSignal(false)
	progress := ui.NewSignal(-1.0)

	ui.Column().Style(pageStyle).Children(func() {
		pageTitle("配置管理")
		section("配置", "", func() {
			for i := range proto.NumConfigs {
				ui.Row().Style(rowStyle).Children(func() {
					ui.Text(func() string {
						mark := "  "
						if a.cfg.Get() == i {
							mark = "● "
						}
						names := a.cfgNames.Get()
						if !configExists(i, names) {
							return fmt.Sprintf("%s配置 %d · 未创建", mark, i+1)
						}
						return mark + configLabel(i, names[i])
					}).Style(grow)
					ui.Show(func() bool { return configExists(i, a.cfgNames.Get()) }, func() {
						ui.Button("切换").Label(fmt.Sprintf("切换到配置 %d", i+1)).
							Disabled(func() bool { return a.cfg.Get() == i }).OnClick(func() { a.switchConfig(i) })
						ui.Button("重命名").Label(fmt.Sprintf("重命名配置 %d", i+1)).OnClick(func() {
							nameIdx.Set(i)
							creating.Set(false)
							draft.Set(a.cfgNames.Peek()[i])
							naming.Set(true)
						})
						ui.Button("删除").Label(fmt.Sprintf("删除配置 %d", i+1)).Disabled(i == 0).OnClick(func() {
							nameIdx.Set(i)
							deleting.Set(true)
						})
					}, func() {
						ui.Button("新建").Label(fmt.Sprintf("新建配置 %d", i+1)).OnClick(func() {
							nameIdx.Set(i)
							creating.Set(true)
							draft.Set(fmt.Sprintf("配置%d", i+1))
							naming.Set(true)
						})
					})
				})
			}
		})
		section("导入与导出", "把当前配置（DPI、按键、宏、性能参数）保存为 JSON 文件，或从文件恢复到当前配置。", func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button("导出当前配置…").Disabled(func() bool { return progress.Get() >= 0 }).OnClick(func() { a.exportSnapshot(progress) })
				ui.Button("导入到当前配置…").Disabled(func() bool { return progress.Get() >= 0 }).OnClick(func() { a.importSnapshot(progress) })
				ui.Show(func() bool { return progress.Get() >= 0 }, func() {
					ui.ProgressBar(func() float64 { return progress.Get() / 100 }).Style(s.Width(160))
				})
			})
		})
	})

	ui.Dialog(naming, func(panel ui.Element) {
		panel.Style(s.Width(360), s.Padding(20), s.Gap(12))
		ui.Text(func() string {
			if creating.Get() {
				return fmt.Sprintf("新建配置 %d", nameIdx.Get()+1)
			}
			return fmt.Sprintf("重命名配置 %d", nameIdx.Get()+1)
		}).Style(headStyle)
		ui.Field("名称", func() {
			ui.TextInput(draft).Placeholder("配置名称")
		}).Error(func() string { return validName(draft.Get()) })
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
			ui.Button("取消").OnClick(func() { naming.Set(false) })
			ui.PrimaryButton("确定").Disabled(func() bool { return validName(draft.Get()) != "" }).OnClick(func() {
				naming.Set(false)
				a.nameConfig(nameIdx.Peek(), strings.TrimSpace(draft.Peek()), creating.Peek())
			})
		})
	})
	ui.AlertDialog(deleting, func() string { return fmt.Sprintf("删除配置 %d？", nameIdx.Get()+1) },
		"配置中的 DPI、按键与参数将恢复为出厂设置，且无法撤销。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "删除", Destructive: true, OnClick: func() { a.deleteConfig(nameIdx.Peek()) }},
	)
}

// switchConfig makes configuration i the active one.
func (a *App) switchConfig(i int) {
	a.do("切换配置", func(m *device.Mouse) error { return m.SetCurrentConfig(i) }, func() {
		a.cfg.Set(i)
		a.loaded.Set(false)
		a.loadConfig(i)
		a.say(Success, "已切换到配置 %d", i+1)
	})
}

// nameConfig creates or renames configuration i.
//
// Parameters: i the configuration; name its name; create whether it is new.
func (a *App) nameConfig(i int, name string, create bool) {
	what := "重命名配置"
	job := func(m *device.Mouse) error { return m.RenameConfig(i, name) }
	if create {
		what = "新建配置"
		job = func(m *device.Mouse) error { return m.CreateConfig(i, name) }
	}
	a.do(what, job, func() {
		a.cfgNames.Update(func(n [proto.NumConfigs]string) [proto.NumConfigs]string { n[i] = name; return n })
		a.say(Success, "配置 %d 已命名为 %s", i+1, name)
	})
}

// deleteConfig deletes configuration i, falling back to the first.
func (a *App) deleteConfig(i int) {
	wasActive := a.cfg.Peek() == i
	a.do("删除配置", func(m *device.Mouse) error { return m.DeleteConfig(i) }, func() {
		a.cfgNames.Update(func(n [proto.NumConfigs]string) [proto.NumConfigs]string { n[i] = ""; return n })
		if wasActive {
			a.cfg.Set(0)
			a.loaded.Set(false)
			a.loadConfig(0)
		}
		a.say(Success, "配置 %d 已删除", i+1)
	})
}

// exportSnapshot saves the active configuration to a file.
//
// Parameters: progress shows the work, 0..100, -1 when idle.
func (a *App) exportSnapshot(progress *ui.Signal[float64]) {
	cfg := a.cfg.Peek()
	var snap proto.Snapshot
	progress.Set(0)
	report := func(pct int) { a.post(func() { progress.Set(float64(pct)) }) }
	m := a.mouse
	if m == nil {
		progress.Set(-1)
		a.say(Failure, "导出配置：鼠标未连接")
		return
	}
	a.busy.Update(func(n int) int { return n + 1 })
	a.enqueue(func() {
		var err error
		snap, err = m.Snapshot(cfg, report)
		var data []byte
		if err == nil {
			snap.Meta.DeviceModel = proto.SnapshotModel
			snap.Meta.DeviceType = proto.SnapshotType
			snap.Meta.SDKVersion = proto.SDKVersion
			snap.Meta.Timestamp = time.Now().UnixMilli()
			data, err = json.MarshalIndent(snap, "", "  ")
		}
		a.post(func() {
			a.busy.Update(func(n int) int { return n - 1 })
			progress.Set(-1)
			if err != nil {
				a.say(Failure, "导出配置失败：%v", err)
				return
			}
			name := fmt.Sprintf("VT2MAX-配置%d-%s.json", cfg+1, time.Now().Format("20060102-150405"))
			a.goOff(func() {
				path, err := a.p.SaveFile(name, data)
				a.post(func() {
					switch {
					case err != nil:
						a.say(Failure, "保存文件失败：%v", err)
					case path == "":
						a.say(Info, "已取消导出")
					default:
						a.say(Success, "配置已导出到 %s", path)
					}
				})
			})
		})
	})
}

// importSnapshot restores a snapshot file into the active configuration.
//
// Parameters: progress shows the work, 0..100, -1 when idle.
func (a *App) importSnapshot(progress *ui.Signal[float64]) {
	cfg := a.cfg.Peek()
	a.goOff(func() {
		data, path, err := a.p.OpenFile()
		var snap proto.Snapshot
		if err == nil && path != "" {
			snap, err = proto.ParseSnapshot(data)
		}
		a.post(func() {
			switch {
			case err != nil:
				a.say(Failure, "读取配置文件失败：%v", err)
				return
			case path == "":
				a.say(Info, "已取消导入")
				return
			}
			m := a.mouse
			if m == nil {
				a.say(Failure, "导入配置：鼠标未连接")
				return
			}
			progress.Set(0)
			a.busy.Update(func(n int) int { return n + 1 })
			a.enqueue(func() {
				err := m.ApplySnapshot(cfg, snap, func(pct int) { a.post(func() { progress.Set(float64(pct)) }) })
				a.post(func() {
					a.busy.Update(func(n int) int { return n - 1 })
					progress.Set(-1)
					if err != nil {
						a.say(Failure, "导入配置失败：%v", err)
						return
					}
					a.say(Success, "已从 %s 导入到配置 %d", path, cfg+1)
					a.Reload()
				})
			})
		})
	})
}

// pairPage pairs the mouse with its receiver.
func (a *App) pairPage() {
	pairing := ui.NewSignal(false)
	result := ui.NewSignal("")
	var cancel context.CancelFunc
	ui.Column().Style(pageStyle).Children(func() {
		pageTitle("无线配对")
		section("配对", "", func() {
			ui.Show(a.wireless.Get, func() {
				// The vendor's steps (web driver's pairing.step1/step2): the
				// mouse looks for a receiver when it is switched on.
				ui.Text("1. 保持接收器插在电脑上，鼠标不要连接数据线。").Style(s.FontSize(13))
				ui.Text("2. 点击“开始配对”，接收器等待鼠标约 35 秒。").Style(s.FontSize(13))
				ui.Text("3. 在这段时间内，把鼠标底部的电源开关先拨到 OFF，再拨到 ON。").Style(s.FontSize(13))
				ui.Text("配对过程中接收器可能会重新连接，请勿拔出。").Style(mutedStyle)
				ui.Row().Style(rowStyle).Children(func() {
					ui.PrimaryButton("开始配对").Disabled(pairing.Get).OnClick(func() {
						ctx, c := context.WithTimeout(context.Background(), 40*time.Second)
						cancel = c
						pairing.Set(true)
						result.Set("")
						var ok bool
						a.do("配对", func(m *device.Mouse) error {
							var err error
							ok, err = m.Pair(ctx, a.p.Reconnect)
							return err
						}, func() {
							if ok {
								result.Set("配对成功")
								// The mouse is reachable now; show its settings.
								a.Reload()
							} else {
								result.Set("未完成配对：请在点击“开始配对”后把鼠标电源开关拨到 OFF 再拨到 ON，然后重试")
							}
						})
						// do reports failures; pairing ends either way.
						a.enqueue(func() { a.post(func() { pairing.Set(false); c() }) })
					})
					ui.Button("取消").Disabled(func() bool { return !pairing.Get() }).OnClick(func() {
						if cancel != nil {
							cancel()
						}
					})
					ui.Show(pairing.Get, func() { ui.Spinner() })
					ui.Text(result).Style(grow)
				})
			}, func() {
				ui.Text("当前通过数据线连接。配对通过 2.4G 接收器进行：请插入接收器并拔掉数据线，本应用会切换到接收器，然后在本页开始配对。").Style(mutedStyle)
			})
		})
	})
}
