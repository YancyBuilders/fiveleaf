package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	mtransfer "github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/smallnest/uix/components/button"

	"fiveleaf/internal/remote"
	"fiveleaf/internal/vfs"
	"fiveleaf/locales"
)

func (a *app) railBesideSidebar() bool {
	return a.railPinned() && !a.window.SidebarClosed && (!a.window.PanelOpen || a.panelSide() != a.pinnedRailSide())
}

func (a *app) railBottomInset() float32 {
	if a.railBesideSidebar() && !a.settings.MicaEnabled {
		return a.pal.metricsOr().pad
	}
	return 0
}

// sidebar is the explorer, the workspace's files in a tree, or the
// changes to commit, as the switch at its top chooses.
func (a *app) sidebar(c *ui.Context, sidebarWidth float32) {
	p := a.pal
	m := p.metricsOr()
	inset := m.pad + m.gap
	sideInset := inset
	if sidebarWidth < 4*m.control+4*m.gap+2*inset {
		sideInset = m.pad
	}
	besideRail := a.railBesideSidebar()
	left, right, bottom := sideInset, sideInset, sideInset
	if besideRail {
		bottom = m.pad
	}
	material := materialOf(c)
	if material.mica() {
		bottom = 0
		if a.settings.SidebarRight {
			left = 0
		} else {
			right = 0
		}
	}
	mirror := besideRail && a.settings.SidebarRight
	shoulder := float32(0)
	if besideRail {
		if mirror {
			right = sidebarRailGap
		} else {
			left = sidebarRailGap
		}
		shoulder = sidebarRailDepth
	}
	width := sidebarWidth - left - right
	inline := a.root != "" && width+shoulder >= 5*m.control+124 && len(pluginSlots()) == 0
	changes := a.changeCount()
	sb := ui.Column(c).Fill().Padding(0, right, bottom, left)
	hovered := sb.Hovered()
	view := a.window.SidebarView
	if view == "agent" {
		view = "sessions"
	}
	canShowDebug := a.root != "" || a.activeEditor() != nil || a.debug.busy()
	if a.root == "" && view != "sessions" && !(view == "debug" && canShowDebug) {
		view = ""
	}
	scm, search, sessions, debug := view == "git", view == "search", agentCapabilityEnabled && view == "sessions", view == "debug"
	pluginView := a.root != "" && a.pluginSidebarView() != ""
	sb.Children(func() {
		// The sidebar is a card of its own: it keeps its rounded corners
		// and its gap around the window, and it does not take the window's
		// transparency, so no desktop shows through the menu.
		card := ui.Column(c.Key("sidebar-surface")).Fill().MinWidth(0).Radius(m.radiusCard).Background(p.sidebarSurface())
		if !besideRail {
			card.Clip()
		}
		if !material.mica() && !besideRail {
			sb.Clip()
			card.Background(p.editor.Mix(p.text, 0.025)).Shadow(0, 3, 10, 0, black.Alpha(0.09))
		} else if material.mica() {
			material.glassCardWithRail(card, p, m.radiusCard+m.pad, besideRail, mirror)
		} else if besideRail {
			card.Background(ui.Transparent).Draw(func(painter *ui.Painter, bounds ui.Rect) {
				drawSidebarRecess(painter, bounds, m.radiusCard, p.sidebarSurface(), ui.Transparent, nil, mirror)
			})
		}
		if a.settings.ProjectTabs && (!a.settings.SidebarRight || mirror) {
			radius := m.radiusCard
			if material.mica() {
				radius += m.pad
			}
			reduced := c.Preferences().ReduceMotion
			card.DrawOver(func(painter *ui.Painter, bounds ui.Rect) {
				paintSidebarSide(painter, bounds, mirror, func() {
					drawSidebarEdge(painter, bounds, radius, shoulder, p, reduced)
				})
			})
		}
		card.Children(func() {
			if !material.mica() && !besideRail {
				ui.Box(c.Key("sidebar-outline")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
					Radius(m.radiusCard).Border(1, p.text.Alpha(0.08)).PassThrough()
			}
			const badgeInset = 7
			headerHeight := float32(tabStripH + 2*badgeInset)
			header := ui.Row(c).Height(headerHeight).Shrink(0).AlignItems(ui.Center).Justify(ui.Center)
			gap := m.gap / 2
			if inline {
				header.Padding(0, m.pad, 0, 2*m.gap).Gap(m.gap)
				if mirror {
					header.Margin(0, -shoulder, 0, 0)
				} else {
					header.Margin(0, 0, 0, -shoulder)
				}
				if width+shoulder < 5*m.control+156 {
					gap = 0
				}
			} else if width < 5*m.control+4*m.gap && len(pluginSlots()) == 0 {
				gap = 0
			}
			header.Children(func() {
				if inline {
					a.sidebarProject(c)
				}
				ui.ScrollHorizontal(c.Key("sidebar-activities")).Height(headerHeight).Shrink(1).MinWidth(0).ScrollbarInsets(0, m.gap).Children(func() {
					ui.Row(c).Height(tabStripH).Margin(badgeInset, 0).Padding(0, m.gap).Gap(gap).AlignItems(ui.Center).Shrink(0).
						Radius(m.radiusCard + 2).Background(p.text.Alpha(0.035)).Children(func() {
						var gitButton, sessionsButton ui.Element
						if a.root != "" {
							a.sidebarSwitch(c, iconFiles, a.withKey(locales.SidebarExplorer(), "view.explorer"), "", !scm && !search && !sessions && !debug && !pluginView, a.showExplorer)
							a.sidebarSwitch(c, iconSearch, a.withKey(locales.SidebarSearch(), "edit.findInFiles"), "", search, func() { a.showSearch(false) })
							gitButton = a.sidebarSwitch(c, iconBranch, a.withKey(locales.SidebarScm(), "view.scm"), "", scm, a.showSourceControl)
						}
						if canShowDebug {
							a.sidebarSwitch(c, iconBug, a.withKey(locales.DebugShow(), "view.debug"), "", debug, a.showDebug)
						}
						if a.root != "" {
							a.pluginSwitches(c)
						}
						pending := a.agentPermissionCount()
						detail := ""
						if pending > 0 {
							detail = locales.AgentPermission()
						}
						if agentCapabilityEnabled {
							sessionsButton = a.sidebarSwitch(c, iconSparkles, locales.CmdViewSessions(), detail, sessions, a.showSessions).ContextMenu(a.openChatsMenu)
						}
						a.activityCount(c.Key("git-count"), gitButton, changes)
						a.activityCount(c.Key("sessions-count"), sessionsButton, pending)
					})
				})
			})
			body := ui.Column(c.Key("view:" + view)).Grow(1).MinHeight(0)
			if besideRail {
				body.Clip()
			}
			body.Children(func() {
				if sessions {
					a.sessionsView(c)
					return
				}
				if debug {
					a.debugView(c, body.Bounds().H)
					return
				}
				if a.root == "" {
					a.noFolder(c)
					return
				}
				if scm {
					a.scmView(c)
					return
				}
				if search {
					a.searchView(c, hovered)
					return
				}
				if pluginView {
					a.pluginSidebar(c)
					return
				}
				if doc := a.outlineEditor(); doc != nil && doc.outline != nil && doc.outline.maximized {
					if !a.focusFiles && !a.window.OutlineClosed {
						a.fileOutline(c, doc, body.Bounds().H, width)
						return
					}
					doc.outline.maximized = false
				}
				// Keep file actions beside the folder they affect.
				empty := a.tree.Loaded(a.root) && len(a.tree.Children(a.root)) == 0
				if a.focusFiles {
					a.filesCollapsed = false
				}
				ui.Row(c).Height(m.row+2*m.gap).Shrink(0).Padding(0, m.inset).Gap(m.gap / 2).AlignItems(ui.Center).ContextMenu(func(m *ui.Menu) {
					if m.Item(locales.CmdViewCompactFolders()).Checked(a.settings.ExplorerCompactFolders).Chosen() {
						a.toggleCompactFolders()
					}
				}).Children(func() {
					name := filepath.Base(a.root)
					if inline {
						name = locales.SidebarFiles()
					}
					heading := ui.ButtonBase(c.Key("files-heading")).Row().Grow(1).MinWidth(0).Height(28).Gap(6).AlignItems(ui.Center).Justify(ui.Start).Label(locales.SidebarFiles() + " · " + filepath.Base(a.root)).Tooltip(a.root)
					heading.Children(func() {
						chevron(c, !a.filesCollapsed).FontSize(11).TextColor(p.muted).Shrink(0)
						ui.Text(c, name).FontSize(13).FontWeight(600).TextColor(p.text).SingleLine().Shrink(1).MinWidth(0)
					})
					if heading.Clicked() {
						a.filesCollapsed = !a.filesCollapsed
					}
					if !empty || a.creating != nil || a.filesCollapsed {
						if a.iconButton(c, iconFilePlus, locales.NewFileEllipsis(), false).Clicked() {
							a.startExplorerDraft(a.targetDir(), false)
						}
						if a.iconButton(c, iconFolderPlus, locales.NewFolderEllipsis(), false).Clicked() {
							a.startExplorerDraft(a.targetDir(), true)
						}
					}
					a.iconButton(c, iconMore, locales.MenuOpenRecentMore(), false).Menu(func(menu *ui.Menu) {
						if menu.Item(locales.CmdGoQuickOpen()).Chosen() {
							a.openQuick("")
						}
						if menu.Item(locales.RefreshExplorer()).Chosen() {
							a.tree.Refresh()
							a.indexRead.Invalidate()
						}
						if menu.Item(locales.CollapseFolders()).Chosen() {
							a.files.Open.Clear()
						}
						if menu.Item(locales.CmdViewCompactFolders()).Checked(a.settings.ExplorerCompactFolders).Chosen() {
							a.toggleCompactFolders()
						}
					})
				})
				if a.filesCollapsed {
					ui.Spacer(c)
				} else {
					if a.creating != nil {
						a.explorerDraftView(c)
					} else if empty {
						a.emptyFolder(c)
					}
					if a.conn != nil && !a.tree.Loaded(a.root) {
						a.remoteTreeWaits(c)
						return
					}
					a.fileTree(c)
				}
				if doc := a.outlineEditor(); doc != nil {
					a.fileOutline(c, doc, body.Bounds().H, width)
				}
			})
			a.sidebarStatus(c, width, shoulder, changes)
		})
	})
}

func (a *app) sidebarFileLayout(c *ui.Context, tree *bool) {
	selected := 0
	if *tree {
		selected = 1
	}
	palette := a.pal
	parts := ui.SegmentedBase(c, &selected, 2)
	parts.Track.AlignSelf(ui.Center).Padding(2).
		Radius(6).Background(palette.text.Alpha(0.05)).Label(locales.SidebarFileLayout()).Children(func() {
		for index, icon := range []*ui.SVG{iconList, iconListTree} {
			label := locales.SidebarFlatList()
			if index == 1 {
				label = locales.SidebarFolderTree()
			}
			button := parts.Segment(index).Size(24, 22).Radius(5).Label(label).Tooltip(label)
			tint := palette.muted
			switch {
			case index == selected:
				face := palette.editor
				if palette.dark {
					face = face.Mix(palette.text, 0.12)
				}
				button.Background(face)
				tint = palette.accent
			case button.Hovered():
				button.Background(palette.hover)
			}
			button.Children(func() { ui.Icon(c, icon).FontSize(14).TextColor(tint) })
		}
	})
	if next := selected == 1; next != *tree {
		*tree = next
		a.settings.Changed()
	}
}

// emptyFolder is what the explorer shows of a folder with no files yet,
// with buttons that make the first, as noFolder is for no folder.
func (a *app) emptyFolder(c *ui.Context) {
	p := a.pal
	ui.Column(c.Key("empty-folder")).Padding(10, 14, 8, 14).Gap(8).Shrink(0).Children(func() {
		ui.Text(c, locales.FolderEmpty()).FontSize(12).TextColor(p.muted).Margin(0, 0, 5, 0)
		action := func(label string, icon *ui.SVG, folder bool) {
			control := ui.ButtonBase(c.Key(label)).Row().FillWidth().Height(35).Radius(8).Padding(0, 10).Gap(9).Justify(ui.Start).AlignItems(ui.Center).Label(label).Tooltip(label).Transition(hoverFade)
			ink, face := p.text, p.text.Alpha(0.06)
			if !folder {
				face = p.accent.Alpha(0.16)
				ink = legible(p.accent, p.dark, face.Over(p.sidebarSurface()), p.chrome)
				control.Border(1, p.accent.Alpha(0.35))
			}
			if control.Hovered() || control.FocusVisible() {
				face = p.hover.Over(face)
			}
			control.Background(face).Children(func() {
				ui.Icon(c, icon).FontSize(17).TextColor(ink).Shrink(0)
				ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(ink).SingleLine().Shrink(1).MinWidth(0)
			})
			if control.Clicked() {
				a.startExplorerDraft(a.root, folder)
			}
		}
		action(locales.NewFileTitle(), iconFilePlus, false)
		action(locales.NewFolderTitle(), iconFolderPlus, true)
	})
}

const (
	explorerRowH   = 21
	explorerIndent = 18
	treeStep       = 8
)

func (p *palette) sidebarSelection() (ui.Color, ui.Color) {
	face := white
	if p.dark {
		face = p.chrome.Mix(white, 0.10)
	}
	return face, legible(p.accent.Mix(p.text, 0.22), p.dark, face, p.chrome)
}

func (a *app) sidebarSwitch(c *ui.Context, icon *ui.SVG, label, detail string, on bool, show func()) ui.Element {
	p := a.pal
	m := p.metricsOr()
	b := ui.ButtonBase(c.Key(label)).Size(m.control, 28).Radius(7).Justify(ui.Center).AlignItems(ui.Center).
		Label(label).Description(cmp.Or(detail, label)).Role(ui.RoleRadio).Selected(on)
	ui.TooltipBase(c, b, func(tip ui.Element) {
		theme := c.Theme()
		hint := label
		if detail != "" {
			hint += " · " + detail
		}
		tip.AttachTo(b, ui.AnchorBottom, ui.AnchorTop).Margin(m.gap, 0, 0, 0).
			MaxWidth(theme.Space(80)).Padding(m.gap, 2*m.gap).Radius(m.radius).
			Background(cmp.Or(theme.Inverse, theme.Text)).TextColor(cmp.Or(theme.InverseText, theme.Background)).FontSize(m.textSmall).
			Shadow(0, 2, 8, 0, p.shadow).Children(func() { ui.Text(c, hint) })
	})
	if on && a.sidebarRevealed != label {
		b.ScrollIntoView()
		a.sidebarRevealed = label
	}
	col := p.muted
	if on {
		face, ink := p.sidebarSelection()
		b.Background(face).Shadow(0, 1, 3, 0, black.Alpha(0.08))
		col = ink
	} else if b.Hovered() || b.FocusVisible() {
		b.Background(p.hover)
		col = p.text
	}
	b.Transition(hoverFade)
	pressPose(b)
	b.Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(col)
		if on {
			width := min(float32(8), m.control-4)
			ui.Box(c.Key("selected-indicator")).Absolute().Left((m.control-width)/2).Bottom(1).
				Size(width, 2).Radius(1).Background(col)
		}
	})
	if b.Clicked() {
		show()
	}
	return b
}

func (a *app) activityCount(c *ui.Context, button ui.Element, count int) {
	if count <= 0 || !button.Valid() {
		return
	}
	p, m := a.pal, a.pal.metricsOr()
	label := fmt.Sprint(count)
	if count > 99 {
		label = "99+"
	}
	ui.Text(c, label).AttachTo(button, ui.AnchorTopRight, ui.AnchorTopRight).Top(-7).Left(4).PassThrough().
		FontSize(m.textMicro).FontWeight(m.weightBold).FontFeatures("tnum").Padding(0, 2).Radius(m.radiusFull).
		MinWidth(15).TextAlign(ui.Center).Background(legible(sidebarAmber(p), false, white)).Border(1, p.chrome).TextColor(white).
		ContentTransition(ui.ContentTransition{Numeric: true}).Transition(dotPop)
}

func (a *app) noFolder(c *ui.Context) {
	p := a.pal
	m := p.metricsOr()
	// As source control shows a folder without a repository.
	ui.Column(c).Padding(28, 20, 16, 20).Gap(8).AlignItems(ui.Center).Children(func() {
		popUp(ui.Box(c.Key("badge")).Size(44, 44).Radius(22).Background(p.text.Alpha(0.06)).Justify(ui.Center).AlignItems(ui.Center)).Children(func() {
			ui.Icon(c, iconFolderOpen).FontSize(20).TextColor(p.muted)
		})
		ui.Text(c, locales.NoFolderOpen()).FontSize(m.textBody).FontWeight(m.weightBold).TextColor(p.text).Margin(4, 0, 0, 0)
		ui.Text(c, locales.NoFolderDetail()).
			FontSize(m.textBody).TextColor(p.muted).TextAlign(ui.Center).LineHeight(1.45)
		compactActionRow(c, ui.Center).Margin(m.gap, 0, 0, 0).Children(func() {
			if compactActionButton(c, locales.OpenFolder(), iconFolderOpen, button.Primary).Clicked() {
				a.chooseFolder()
			}
			if remoteSupported && compactActionButton(c.Key("no-folder-remote"), locales.CmdRemoteConnect(), iconServer, button.Secondary).Clicked() {
				a.openRemotePicker()
			}
		})
	})
}

// fileTree shows the files: a click on a folder opens or closes it, on a
// file shows it in the editor.
func (a *app) fileTree(c *ui.Context) {
	p := a.pal
	m := p.metricsOr()
	t := a.tree
	t.Load(a.root)
	activePath := ""
	if t := a.activeTab(); t != nil {
		activePath = t.path()
	}
	// Follow the document shown: open the folders above it and choose it.
	if activePath != a.treeSynced {
		a.treeSynced = activePath
		// A file outside the folder has no row: none is chosen in its place.
		if activePath != "" && !strings.HasPrefix(activePath, a.root+string(filepath.Separator)) {
			a.fileRow, a.selectInTree = -1, ""
		}
		a.revealInTree(activePath)
	}
	chosen := a.explorerChoice()
	wasCompact := a.explorer.compact
	a.explorer = a.explorerRows()
	view := a.explorer
	children := view.children
	now := c.Now()
	a.treeOpening.note(&a.files.Open, now)
	base := c.Theme()
	quiet := *base
	quiet.Accent, quiet.AccentText, quiet.SurfaceHover = ui.Transparent, p.text, p.hover
	quiet.TextMuted = p.muted
	quiet.Radius = m.radiusCard
	c.SetTheme(&quiet)
	accent := p.accent
	selectionFill := accent.Alpha(0.11)
	selectedInk := legible(accent, p.dark, selectionFill.Over(p.sidebarSurface()), selectionFill.Over(p.editor.Mix(p.text, 0.025)))
	var clicked, kept string
	var action func()
	// end is where the last row ends, while it shows: a click below it is
	// on no file. top is where the first row starts, while it shows.
	end, top := float32(-1), float32(-1)
	// activeDir is the folder of the document shown, whose guide is
	// brighter, as the block of the caret's is in the editor.
	activeDir := ""
	if activePath != "" {
		activeDir = filepath.Dir(activePath)
	}
	out := ui.Outline(c.Key("files"), &a.files, view.roots, children, func(path string) {
		isDir := t.IsDir(path)
		entry := view.rows[path]
		name := entry.name
		selected := a.explorerChoice() == path
		row := ui.Row(c).Grow(1).MinWidth(0).Gap(7).Padding(0, m.inset, 0, 0).AlignItems(ui.Center).Height(explorerRowH + 1)
		if entry.first != path {
			// A long chain is cut off at the sidebar's edge.
			row.Tooltip(t.Rel(path))
		}
		if n := a.files.Rows(); n > 0 && a.files.Item(n-1) == path {
			if r := row.Bounds(); r.H > 0 {
				end = r.Y + r.H
			}
		}
		if n := a.files.Rows(); n > 0 && a.files.Item(0) == path {
			if r := row.Bounds(); r.H > 0 {
				top = r.Y
			}
		}
		if entry.depth > 0 || selected {
			row.Draw(func(painter *ui.Painter, bounds ui.Rect) {
				if entry.depth > 0 {
					a.treeGuides(painter, bounds, path, entry.depth, activeDir)
				}
				if selected {
					drawExplorerSelection(painter, bounds, selectionFill, selectedInk, 7, isDir)
				}
			})
		}
		if entry.depth > 0 {
			// The rows of a folder just opened fade in.
			if k := a.treeOpening.shown(entry.parent, now); k < 1 {
				row.Opacity(k)
				c.AnimationFrame()
			}
		}
		if row.Clicked() {
			clicked = path
		}
		// The row, not the list's, takes the clicks, and so the double
		// click that keeps a file open.
		if row.DoubleClicked() && !isDir {
			kept = path
		}
		if !isDir {
			a.dragFile(row, &fileDrag{path: path})
		} else if a.host.nativeDrags() {
			// A folder drags out to other apps as the folder; within
			// FiveLeaf it drags nowhere.
			row.DragDataFrom(func() mtransfer.Data { return fileDragData(path) })
		}
		// Files of the Finder dropped on a row copy into its folder, up to
		// a host for a remote folder.
		if paths := row.DroppedFiles(); paths != nil {
			srcs, into := slices.Clone(paths), path
			if !isDir {
				into = filepath.Dir(path)
			}
			action = func() { a.copyPathsInto(srcs, into) }
		}
		if row.FileDragOver() {
			row.Background(p.accent.Alpha(0.16)).Radius(4)
		}
		row.ContextMenu(func(m *ui.Menu) {
			a.filesMenuBelow = false
			a.pluginMenuItems(m, "explorer/context", path)
			if !isDir {
				a.explorerCompareMenu(m, path, &action)
				if m.Item(locales.CmdAgentAddFile()).Chosen() {
					action = func() { a.addAgentFile(path) }
				}
				m.Separator()
			}
			dir := path
			if !isDir {
				dir = filepath.Dir(path)
			}
			if m.Item(locales.NewFileEllipsis()).Chosen() {
				action = func() { a.startExplorerDraft(dir, false) }
			}
			if m.Item(locales.NewFolderEllipsis()).Chosen() {
				action = func() { a.startExplorerDraft(dir, true) }
			}
			m.Separator()
			if a.conn == nil && m.Item(revealLabel()).Chosen() {
				action = func() { a.host.reveal(path) }
			}
			if !isDir && m.Item(locales.OpenInTerminal()).Chosen() {
				action = func() { a.openTerminal(dir) }
			}
			if isDir && m.Item(locales.OpenInTerminal()).Chosen() {
				action = func() { a.openTerminal(path) }
			}
			if isDir && m.Item(locales.FindInFolderEllipsis()).Chosen() {
				action = func() { a.searchInFolder(t.Rel(path)) }
			}
			m.Separator()
			if _, changed := a.repositoryForPath(path).git.entries[path]; changed && !isDir {
				if m.Item(locales.CmdGitOpenChanges()).Chosen() {
					action = func() { a.repositoryForPath(path).showChanges(diffTarget{path: path, any: true}, true) }
				}
				m.Separator()
			}
			if m.Item(locales.CopyLabel()).Chosen() {
				action = func() { a.copyFiles(path) }
			}
			if m.Item(locales.PasteLabel()).Disabled(len(a.clipboardSources()) == 0).Chosen() {
				action = func() { a.pasteFiles(dir) }
			}
			m.Separator()
			if a.conn != nil {
				if m.Item(locales.UploadEllipsis()).Chosen() {
					action = func() { a.askUpload(dir) }
				}
				if m.Item(locales.DownloadEllipsis()).Chosen() {
					action = func() { a.askDownload(path) }
				}
				m.Separator()
			}
			if m.Item(locales.CopyPath()).Chosen() {
				action = func() { a.services.WriteClipboard(hostPath(path)) }
			}
			if m.Item(locales.CopyRelativePath()).Chosen() {
				action = func() { a.services.WriteClipboard(t.Rel(path)) }
			}
			if !isDir && a.repositoryForPath(path).git.repo != nil {
				m.Separator()
				if m.Item(locales.CmdGitOpenFileOnRemote()).Chosen() {
					action = func() { a.fileOnRemote(path, nil, false) }
				}
				if m.Item(locales.CmdGitCopyPermalink()).Chosen() {
					action = func() { a.fileOnRemote(path, nil, true) }
				}
			}
			m.Separator()
			if m.Item(locales.RenameEllipsis()).Chosen() {
				action = func() { a.askRename(path) }
			}
			if m.Item(a.trashLabel()).Chosen() {
				action = func() { a.trash(path) }
			}
		})
		row.Children(func() {
			ignored := a.isIgnored(path)
			icon, col := a.folderIcon(name, a.files.Open.Has(path))
			if !isDir {
				icon, col = a.fileIcon(name)
			}
			if selected && (icon == iconFolder || icon == iconFolderOpen || icon == iconFile) {
				col = selectedInk
			} else if ignored {
				col = col.Alpha(0.5)
			} else if icon == iconFolder || icon == iconFolderOpen {
				col = langColor(p, "#9caeff", "#667fdf")
			} else if icon == iconFile {
				col = p.muted.Mix(accent, 0.18)
			}
			iconThemeView(c, p, icon, col, 15)
			label := ui.Text(c, name).FontSize(m.textBody + 0.5).SingleLine().Shrink(1).MinWidth(0).TextColor(p.text.Mix(accent, 0.16))
			if isDir || selected {
				label.FontWeight(m.weightMedium)
			}
			// What Git has of the file: its letter, or a dot by a folder
			// that has changes.
			var letter byte
			if isDir {
				letter = a.chainLetter(path, entry.first)
			} else if e, ok := a.repositoryForPath(path).git.entries[path]; ok {
				letter = e.Letter()
			}
			switch i := a.docIndex(path); {
			case i >= 0 && a.docs[i].dirty():
				label.TextColor(p.modifiedFg)
			case selected:
				label.TextColor(selectedInk)
			case ignored:
				label.TextColor(p.faint)
			case letter == 'C' || letter == 'D':
				label.TextColor(gitColor(p, letter))
			case path != activePath && !isDir:
				label.TextColor(mix(p.text, p.muted, 0.28))
			}
			if path == a.explorerCompareBase {
				ui.Icon(c, iconDiff).FontSize(12).TextColor(p.accent).Shrink(0).
					Label(locales.ExplorerMarkedForCompare()).Tooltip(locales.ExplorerMarkedForCompare())
			}
			if letter == 0 {
				return
			}
			ui.Spacer(c)
			ink := gitColor(p, letter)
			if isDir {
				if letter != 'C' && letter != 'D' {
					ink = sidebarAmber(p)
				}
				sidebarDot(c, ink)
				return
			}
			if letter == 'U' || letter == 'A' {
				ink = selectedInk
			}
			ui.Text(c, string(letter)).FontSize(m.textMicro+0.5).FontWeight(m.weightBold).Font(a.font.family).
				MinWidth(15).TextAlign(ui.Center).Radius(5).Border(1, ink.Alpha(0.18)).Background(ink.Alpha(0.065)).TextColor(ink).Shrink(0)
		})
	}).Grow(1).MinHeight(0).Padding(0, 1, m.gap*2, m.pad).Gap(0)
	// A newly read chain may replace the chosen folder's row with its
	// last folder. Keep the choice on that row, not a neighbor's index.
	selection := ""
	if a.selectInTree != "" {
		selection = view.members[a.selectInTree]
	} else if row, exists := view.rows[chosen]; t.IsDir(chosen) && (wasCompact || view.compact) && (!exists || !row.visible) {
		selection = view.selection(chosen)
	}
	if selection != "" {
		for i := range a.files.Rows() {
			if a.files.Item(i) == selection {
				a.fileRow = i
				if a.selectInTree != "" {
					a.selectInTree = ""
					a.files.List.ScrollIntoView(i)
				}
				break
			}
		}
	}
	if first, _ := a.files.List.Visible(); a.files.Rows() > 0 && (first > 0 || top >= 0 && top < out.Bounds().Y-0.5) {
		// A shadow under the folder's row, as the files scroll up under it.
		out.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			pt.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 6}, ui.LinearGradient{
				From: p.shadow, To: p.shadow.Alpha(0), Angle: 180,
			}, 0)
		})
	}
	a.takeKeys(out, placeExplorer, a.explorerInput)
	out.Bind(&a.filesView)
	if a.focusFiles {
		a.focusFiles = false
		// Not from a box open over the window, which keeps the keyboard.
		if !a.quick.open && a.prompt == nil && a.confirm == nil {
			a.filesView.Focus()
		}
	}
	// Below the rows, into the workspace.
	if paths := out.DroppedFiles(); paths != nil {
		srcs := slices.Clone(paths)
		action = func() { a.copyPathsInto(srcs, a.root) }
	}
	// The space below the files, while the last shows: a click there
	// chooses none, so that new files go in the workspace, and its menu is
	// the workspace's. The pointer is followed only then.
	below := false
	if end >= 0 {
		_, y, over := out.PointerPosition()
		below = over && out.Bounds().Y+y > end
	}
	if out.Clicked() && clicked == "" && below {
		a.fileRow = -1
	}
	if clicked != "" || out.Clicked() {
		a.filesMenuBelow = false
	}
	out.ContextMenu(func(m *ui.Menu) {
		// Beside a row, as by its arrow, no menu: an empty one does not
		// open. The function runs again for the item chosen, with the
		// pointer where the item was, over the rows or the editor: the
		// place the menu opened at decides.
		if below {
			a.filesMenuBelow = true
		}
		if !a.filesMenuBelow {
			return
		}
		a.fileRow = -1
		if m.Item(locales.NewFileEllipsis()).Chosen() {
			action = func() { a.askNewEntry(a.root, false) }
		}
		if m.Item(locales.NewFolderEllipsis()).Chosen() {
			action = func() { a.askNewEntry(a.root, true) }
		}
		m.Separator()
		if a.conn == nil && m.Item(revealLabel()).Chosen() {
			action = func() { a.host.reveal(a.root) }
		}
		if m.Item(locales.OpenInTerminal()).Chosen() {
			action = func() { a.openTerminal(a.root) }
		}
		m.Separator()
		if m.Item(locales.PasteLabel()).Disabled(len(a.clipboardSources()) == 0).Chosen() {
			action = func() { a.pasteFiles(a.root) }
		}
		if a.conn != nil && m.Item(locales.UploadEllipsis()).Chosen() {
			action = func() { a.askUpload(a.root) }
		}
	})
	if a.files.List.Shortcut(c, 0, ui.KeyEscape) {
		a.fileRow = -1
	}
	c.SetTheme(base)
	if action != nil {
		action()
	}
	// A file chosen otherwise than by a click on its name, as by a click
	// beside it, the arrows or typing its first letters, shows as well.
	if out.Changed() && clicked == "" && a.fileRow >= 0 && a.fileRow < a.files.Rows() {
		if path := a.files.Item(a.fileRow); !t.IsDir(path) {
			clicked = path
		}
	}
	if out.Submitted() && a.fileRow >= 0 && a.fileRow < a.files.Rows() {
		// Enter: keep the file open with the focus.
		if path := a.files.Item(a.fileRow); !t.IsDir(path) {
			a.openFile(path, true)
		}
	}
	if clicked != "" {
		for i := range a.files.Rows() {
			if a.files.Item(i) == clicked {
				a.fileRow = i
			}
		}
		if t.IsDir(clicked) {
			if a.files.Open.Has(clicked) {
				a.files.Open.Remove(clicked)
			} else {
				a.files.Open.Add(clicked)
			}
		} else if kept != clicked {
			a.previewFile(clicked)
		}
	}
	if kept != "" {
		// A double click: keep the file open with the focus.
		a.openFile(kept, true)
	}
}

// treeOpening follows the folders of the tree as they open, so that
// their rows come in rather than pop: the folders open in the last frame,
// and when each of those that opened since did.
type treeOpening struct {
	open   map[string]bool
	opened map[string]time.Time
}

// note takes the folders open at now: one that was not opens. The first
// frame takes them alone, as the tree shows as it was left.
func (o *treeOpening) note(open *ui.Selection[string], now time.Time) {
	first := o.open == nil
	if first {
		o.open, o.opened = map[string]bool{}, map[string]time.Time{}
	}
	for dir, at := range o.opened {
		if now.Sub(at) >= motionShow {
			delete(o.opened, dir)
		}
	}
	if !first && open.Len() == len(o.open) {
		same := true
		for dir := range open.All() {
			if !o.open[dir] {
				same = false
				break
			}
		}
		if same {
			return
		}
	}
	for dir := range open.All() {
		if !first && !o.open[dir] {
			o.opened[dir] = now
		}
	}
	clear(o.open)
	for dir := range open.All() {
		o.open[dir] = true
	}
}

// shown returns how far in the rows of folder dir are at now, from 0,
// as it opens, to 1.
func (o *treeOpening) shown(dir string, now time.Time) float32 {
	at, ok := o.opened[dir]
	if !ok {
		return 1
	}
	return ui.EaseOut(min(float32(now.Sub(at))/float32(motionShow), 1))
}

func drawExplorerSelection(painter *ui.Painter, bounds ui.Rect, fill, ink ui.Color, radius float32, directory bool) {
	indent := painter.Theme().Space(2.5)
	if directory {
		indent = painter.Theme().Space(5)
	}
	area := ui.Rect{X: bounds.X - indent, Y: bounds.Y - 2, W: bounds.W + indent - 4, H: bounds.H + 4}
	painter.Fill(area, fill, radius)
	height := area.H * 0.6
	painter.Fill(ui.Rect{X: area.X + 2, Y: area.Y + (area.H-height)/2, W: 2, H: height}, ink, 1)
}

// treeGuides paints the indent guides of a row of the tree, depth deep,
// whose content is in r: a line down from the arrow of each folder above
// it, as VS Code draws them, brighter for the folder of the document shown.
func (a *app) treeGuides(pt *ui.Painter, r ui.Rect, path string, depth int, activeDir string) {
	p, th := a.pal, pt.Theme()
	x0 := treeGuideX(r.X, depth, th.Space(4), th.Space(1))
	gap := th.Space(1)
	y, h := r.Y-gap, r.H+2*gap
	dir := a.explorer.rows[path].parent
	for k := depth - 1; k >= 0; k-- {
		x := x0[k]
		col := p.guide.Alpha(0.55)
		if dir == a.explorer.members[activeDir] {
			col = p.guideNow.Alpha(0.5)
		}
		pt.Fill(ui.Rect{X: x, Y: y, W: 1, H: h}, col, 0)
		dir = a.explorer.rows[dir].parent
	}
}

// treeGuideX returns where the guides of a row depth deep, whose content
// starts at x, go: the middle of the arrow of the folder k levels down, for
// each k under depth. Before the content are the arrow and a gap, and on
// deeper rows their indentation and a gap more.
func treeGuideX(x float32, depth int, arrow, gap float32) []float32 {
	start := x - arrow - gap
	if depth > 0 {
		start -= float32(depth)*explorerIndent + gap
	}
	xs := make([]float32, depth)
	for k := range xs {
		xs[k] = start + arrow/2
		if k > 0 {
			xs[k] += float32(k)*explorerIndent + gap
		}
	}
	return xs
}

// targetDir is where new files go: the folder chosen in the tree, or the
// chosen file's, or the workspace's.
func (a *app) targetDir() string {
	if a.fileRow >= 0 && a.fileRow < a.files.Rows() {
		p := a.files.Item(a.fileRow)
		if a.tree.IsDir(p) {
			return p
		}
		return filepath.Dir(p)
	}
	return a.root
}

// revealInTree opens the folders above a file, and chooses it and scrolls
// to it once the tree lists it.
func (a *app) revealInTree(path string) {
	if a.tree == nil || !strings.HasPrefix(path, a.root+string(filepath.Separator)) {
		return
	}
	a.selectInTree = path
	for d := filepath.Dir(path); d != a.root && len(d) > len(a.root); d = filepath.Dir(d) {
		a.files.Open.Add(d)
		a.tree.Load(d)
	}
}

func (a *app) askNewEntry(dir string, folder bool) {
	a.prompt = a.entryPrompt(dir, folder)
}

type explorerDraft struct {
	*prompt
	dir    string
	folder bool
}

func (a *app) startExplorerDraft(dir string, folder bool) {
	a.filesCollapsed, a.focusFiles = false, false
	a.creating = &explorerDraft{prompt: a.entryPrompt(dir, folder), dir: dir, folder: folder}
	a.invalidate()
}

func (a *app) explorerDraftView(c *ui.Context) {
	draft, palette := a.creating, a.pal
	ui.Column(c.Key("create-entry")).Padding(4, 12, 8, 12).Gap(5).Shrink(0).Children(func() {
		if draft.dir != a.root {
			ui.Text(c, draft.hint).FontSize(11).TextColor(palette.muted).SingleLine().Tooltip(draft.dir)
		}
		ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
			icon := iconFile
			if draft.folder {
				icon = iconFolder
			}
			ui.Icon(c, icon).FontSize(16).TextColor(palette.accent).Shrink(0)
			input := a.textKeys(ui.TextInputBase(c.Key(draft.title), &draft.value)).Grow(1).MinWidth(0).Height(30).Padding(0, 8).FontSize(13).Label(draft.title).Placeholder(draft.title).Radius(6).Background(palette.editor).Border(1, palette.border)
			if !draft.selected {
				draft.selected = true
				input.Focus()
			}
			if input.Focused() {
				input.BorderColor(palette.accent)
			}
			if input.Changed() {
				draft.err = ""
			}
			if input.Shortcut(0, ui.KeyEscape) {
				a.creating = nil
				a.focusFiles = true
			} else if input.Submitted() {
				draft.err = draft.done(draft.value)
				if draft.err == "" {
					a.creating = nil
				}
			}
		})
		message, ink := locales.CreateEntryHint(), palette.muted
		if draft.err != "" {
			message, ink = draft.err, palette.dangerFg
		}
		ui.Text(c, message).FontSize(11).TextColor(ink).Margin(0, 0, 0, 23)
	})
}

func (a *app) entryPrompt(dir string, folder bool) *prompt {
	title := locales.NewFileTitle()
	if folder {
		title = locales.NewFolderTitle()
	}
	return &prompt{title: title, hint: locales.InDir(a.relOrPath(dir)), done: func(name string) string {
		name = strings.TrimSpace(name)
		if name == "" {
			return locales.EnterName()
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		if remote.Is(path) {
			a.newRemoteEntry(dir, path, folder)
			return ""
		}
		if _, err := os.Lstat(path); err == nil {
			return locales.NameExists()
		}
		if folder {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err.Error()
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err.Error()
			}
			if err := os.WriteFile(path, nil, 0o644); err != nil {
				return err.Error()
			}
		}
		a.files.Open.Add(dir)
		a.tree.Refresh()
		a.indexRead.Invalidate()
		if !folder {
			a.openFile(path, true)
		}
		return ""
	}}
}

// hasSlash reports whether a name has a separator of folders in it: a
// slash, which is one on every system, or Windows' backslash there.
func hasSlash(name string) bool {
	return strings.ContainsAny(name, "/"+string(filepath.Separator))
}

func (a *app) askRename(path string) {
	a.prompt = &prompt{title: locales.RenameTitle(), hint: a.relOrPath(path), value: filepath.Base(path), done: func(name string) string {
		name = strings.TrimSpace(name)
		if name == "" || hasSlash(name) {
			return locales.EnterNameNoSlashes()
		}
		to := filepath.Join(filepath.Dir(path), name)
		if to == path {
			return ""
		}
		if remote.Is(path) {
			go func() {
				err := vfs.Rename(path, to)
				a.post(func() {
					if err != nil {
						a.fail("%s", locales.FailRename(filepath.Base(path), err.Error()))
						return
					}
					a.renamed(path, to)
				})
			}()
			return ""
		}
		if _, err := os.Lstat(to); err == nil {
			return locales.NameExists()
		}
		if err := os.Rename(path, to); err != nil {
			return err.Error()
		}
		a.renamed(path, to)
		return ""
	}}
}

// renamed has the open documents follow the files renamed.
func (a *app) renamed(path, to string) {
	if base := a.explorerCompareBase; base == path || inFolder(path, base) {
		a.explorerCompareBase = to + base[len(path):]
	}
	for _, d := range a.docs {
		if d.path == path || strings.HasPrefix(d.path, path+string(filepath.Separator)) {
			if a.tree != nil {
				a.tree.Unwatch(d.path)
			}
			a.setDocumentPath(d, to+d.path[len(path):])
			d.diskGone = false
			if a.tree != nil {
				a.tree.Watch(d.path)
			}
		}
	}
	if a.tree != nil {
		a.tree.Refresh()
	}
	a.indexRead.Invalidate()
	a.indexed = time.Time{}
	a.rememberTabs()
}

// newRemoteEntry makes a file or a folder on a remote folder's host, in
// the background, and opens the file.
func (a *app) newRemoteEntry(dir, path string, folder bool) {
	go func() {
		var err error
		if folder {
			if _, serr := vfs.Lstat(path); serr == nil {
				err = errors.New(locales.ErrNameExists())
			} else {
				err = vfs.MkdirAll(path)
			}
		} else {
			err = vfs.Create(path)
		}
		a.post(func() {
			if err != nil {
				a.fail("%s", locales.FailMake(filepath.Base(path), err.Error()))
				return
			}
			a.files.Open.Add(dir)
			a.tree.Refresh()
			a.indexRead.Invalidate()
			a.indexed = time.Time{}
			if !folder {
				a.openFile(path, true)
			}
		})
	}()
}

// trashLabel is what moving a file to the trash is called, or deleting a
// remote one, which has no trash.
func (a *app) trashLabel() string {
	if a.conn != nil {
		return locales.DeletePermanently()
	}
	return trashLabel()
}

func (a *app) trash(path string) {
	if remote.Is(path) {
		a.present(&confirm{title: locales.DeleteQuestion(filepath.Base(path)),
			message: locales.DeleteRemoteDetail(remote.HostOf(path)),
			ok:      locales.ButtonDelete(), danger: true, run: func() {
				go func() {
					err := vfs.RemoveAll(path)
					a.post(func() {
						if err != nil {
							a.fail("%s", locales.FailDelete(filepath.Base(path), err.Error()))
							return
						}
						a.tree.Refresh()
						a.indexRead.Invalidate()
						a.indexed = time.Time{}
					})
				}()
			}})
		return
	}
	if err := a.host.trash(path); err != nil {
		a.fail("%s", locales.FailMoveTo(filepath.Base(path), trashName(), err.Error()))
		return
	}
	a.tree.Refresh()
	a.indexRead.Invalidate()
}

func (a *app) relOrPath(path string) string {
	if a.root != "" {
		if path == a.root {
			return filepath.Base(a.root)
		}
		if len(path) > len(a.root) && path[len(a.root)] == filepath.Separator && strings.HasPrefix(path, a.root) {
			return filepath.ToSlash(path[len(a.root)+1:])
		}
	}
	return shortenHome(path)
}

// gitColor is the color of a file of a letter of Git's: changed, added,
// removed or in conflict, as text.
func gitColor(p *palette, letter byte) ui.Color {
	switch letter {
	case 'A', 'U':
		return p.addedFg
	case 'D':
		return p.removedFg
	case 'C':
		return p.dangerFg
	}
	return p.modifiedFg
}

// mix blends from toward to by t.
func mix(from, to ui.Color, t float32) ui.Color { return from.Mix(to, t) }
