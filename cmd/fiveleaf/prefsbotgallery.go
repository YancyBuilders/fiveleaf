package main

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

type botTile struct {
	name, key, note string
	role            settings.AgentRole
	preset          *agentRolePreset
}

func (tile botTile) category() int {
	switch tile.key {
	case "preset:implement", "preset:deploy", "preset:explore":
		return 1
	case "preset:test", "preset:diagnose":
		return 2
	case "preset:review", "preset:risk", "preset:compatibility":
		return 3
	case "preset:document":
		return 4
	}
	return 5
}

type botPickerState struct {
	query          string
	category, page int
}

func (w *prefsWindow) startBotPicker() {
	w.botPicking, w.botChoice, w.botPicker = true, "", botPickerState{}
}

func (w *prefsWindow) botGallery(c *ui.Context) {
	pal := w.pal
	picking := w.botPicking
	width, _ := c.Size()
	compact := width-prefsSidebarW < 760
	category, page := &w.botCategory, &w.botPageIndex
	if picking {
		category, page = &w.botPicker.category, &w.botPicker.page
	}
	ui.Row(c.Key("bot-tools")).FillWidth().Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
		if picking {
			if w.botBackTitle(c.Key("back"), locales.BotPickRole()).Clicked() {
				w.botPicking = false
			}
			ui.Spacer(c)
		} else {
			w.botSearchBox(c, &w.botQuery, page)
			w.botFilters(c)
		}
		if picking {
			if settingsAction(c.Key("blank"), locales.BotBlank(), iconChevronRight).Height(36).Clicked() {
				w.botPicking = false
				w.openNamedRole("", settings.AgentRole{}, false)
			}
		} else if w.botPrimary(c.Key("add-role"), locales.PrefsRoleAdd()).Clicked() {
			w.startBotPicker()
		}
	})
	ui.Row(c.Key("categories")).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
		for index, label := range []string{locales.KeysFilterAll(), locales.BotDevelopment(), locales.BotTesting(), locales.BotReviewCategory(), locales.BotDocs(), locales.BotOther()} {
			chip := ui.ButtonBase(c.Key(index)).Label(label).Selected(*category == index).Height(30).Center().Padding(0, 13).Radius(15).Cursor(ui.CursorPointer)
			ink := pal.muted
			if *category == index {
				chip.Background(pal.active)
				ink = pal.accent
			} else if chip.Hovered() || chip.FocusVisible() {
				chip.Background(pal.hover)
			}
			chip.Children(func() { ui.Text(c, label).FontSize(14).FontWeight(500).TextColor(ink) })
			if chip.Clicked() {
				*category, *page = index, 0
			}
		}
		if picking {
			ui.Spacer(c)
			if !compact {
				w.botSearchBox(c, &w.botPicker.query, page)
			}
		} else {
			ui.Spacer(c).Grow(1)
			manage := ui.ButtonBase(c.Key("manage-groups")).Label(locales.BotManage()).Height(30).Padding(0, 6).Cursor(ui.CursorPointer).Children(func() {
				ui.Text(c, locales.BotManage()).FontSize(14).FontWeight(500).TextColor(w.pal.accent)
			})
			if manage.Hovered() || manage.FocusVisible() {
				manage.Background(w.pal.hover)
			}
			manage.Menu(func(menu *ui.Menu) {
				for _, label := range []string{locales.PrefsRoundtableTemplates(), locales.PrefsRoundtableSeats()} {
					if menu.Item(label).Chosen() {
						w.navigate(settings.CatBotGroup, "", nil)
						w.templatesOpen, w.seatsOpen = true, 0
					}
				}
			})
		}
	})
	query := w.botQuery
	var confirm ui.Element
	if picking {
		if compact {
			ui.Row(c.Key("picker-actions")).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
				w.botSearchBox(c, &w.botPicker.query, page)
				ui.Spacer(c)
				confirm = w.botPrimary(c.Key("confirm"), locales.BotUseRole())
			})
		}
		query = w.botPicker.query
	}
	query = strings.ToLower(strings.TrimSpace(query))
	var tiles []botTile
	include := func(tile botTile) {
		if *category != 0 && tile.category() != *category {
			return
		}
		if tile.note == "" {
			tile.note, _, _ = strings.Cut(strings.TrimSpace(tile.role.Prompt), "\n")
			tile.note = cmp.Or(tile.role.Description, tile.note)
		}
		if query == "" || strings.Contains(strings.ToLower(tile.name+" "+tile.note+" "+tile.role.Prompt+" "+tile.role.Agent+" "+tile.role.Model), query) {
			tiles = append(tiles, tile)
		}
	}
	if !picking && w.botSource != 2 {
		for _, name := range slices.Sorted(maps.Keys(w.m.s.AgentRoles)) {
			include(botTile{key: "named:" + name, name: name, role: w.m.s.AgentRoles[name]})
		}
	}
	custom := len(tiles)
	if picking || w.botSource == 2 || w.botSource == 0 && (len(w.m.s.AgentRoles) == 0 || query != "" || w.botCategory != 0) {
		for index := range agentRolePresets {
			preset := &agentRolePresets[index]
			role := w.m.s.AgentRolePresets[preset.id].Resolve("", preset.prompt())
			tile := botTile{key: "preset:" + preset.id, name: preset.name(), role: role, preset: preset}
			if note := botNotes[preset.id]; note != nil && role.Prompt == preset.prompt() {
				tile.note = note()
			}
			include(tile)
		}
	}
	title := locales.AgentBuiltinRoles()
	if picking {
		title = locales.BotPickRole()
	} else if query != "" || w.botCategory != 0 {
		title = locales.PrefsSearchResults()
	} else if custom > 0 || w.botSource == 1 {
		title = locales.PrefTitleAgentRoles()
	}
	if !picking {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(17).FontWeight(600).TextColor(pal.text)
			ui.Text(c, strconv.Itoa(len(tiles))).FontSize(14).TextColor(pal.muted)
		})
	}
	if len(tiles) == 0 {
		if picking && compact {
			confirm.Disabled(true).Opacity(.45).Cursor(ui.CursorDefault)
		}
		w.noneFound(c, locales.SearchNoResults())
	}
	columns := min(3, max(1, int(width-prefsSidebarW-52)/246))
	count := columns * 2
	last := max(0, (len(tiles)-1)/count)
	*page = min(*page, last)
	startIndex := *page * count
	tiles = tiles[startIndex:min(startIndex+count, len(tiles))]
	if picking && len(tiles) > 0 && !slices.ContainsFunc(tiles, func(tile botTile) bool { return tile.key == w.botChoice }) {
		w.botChoice = tiles[0].key
	}
	providers := (&app{settings: w.m.s}).agentProviders()
	for start := 0; start < len(tiles); start += columns {
		ui.Row(c.Key(start)).FillWidth().Gap(14).Children(func() {
			for offset := range columns {
				if start+offset >= len(tiles) {
					ui.Box(c).Basis(0).Grow(1)
					continue
				}
				w.botTile(c, tiles[start+offset], providers, picking)
			}
		})
	}
	if last > 0 {
		ui.Row(c.Key("pages")).AlignSelf(ui.Center).Gap(10).AlignItems(ui.Center).Children(func() {
			if w.iconButton(c, "prev", iconChevronLeft, locales.PreviousPage(), pal.muted, *page == 0) {
				*page--
			}
			ui.Text(c, strconv.Itoa(*page+1)+" / "+strconv.Itoa(last+1)).FontSize(13).TextColor(pal.muted)
			if w.iconButton(c, "next", iconChevronRight, locales.NextPage(), pal.muted, *page == last) {
				*page++
			}
		})
	}
	if picking {
		for _, tile := range tiles {
			if tile.key != w.botChoice {
				continue
			}
			if compact {
				if confirm.Clicked() {
					w.usePickedTile(tile)
				}
				return
			}
			ui.Row(c.Key("selection")).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(pal.border).Padding(18, 0).Gap(12).AlignItems(ui.Center).Children(func() {
				botPortrait(c, pal, tile.preset.icon, tile.key, 38)
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, tile.name).FontWeight(600).FontSize(16).SingleLine().Ellipsis("…")
					ui.Text(c, locales.BotReviewRole()).FontSize(13).TextColor(pal.muted).SingleLine().Ellipsis("…")
				})
				if w.botPrimary(c.Key("confirm"), locales.BotUseRole()).Clicked() {
					w.usePickedTile(tile)
				}
			})
		}
	} else if w.botSource == 0 && query == "" && w.botCategory == 0 {
		ui.Row(c.Key("library")).FillWidth().MinHeight(67).Padding(10, 16).Gap(12).AlignItems(ui.Center).Background(pal.text.Alpha(.04)).Radius(12).Children(func() {
			botPortrait(c, pal, iconClipboardList, "library", 36)
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, locales.BotLibrary()).FontSize(15).FontWeight(500).TextColor(pal.text)
				ui.Text(c, locales.BotLibraryHint(strconv.Itoa(len(agentRolePresets)))).FontSize(13).TextColor(pal.muted).SingleLine().Ellipsis("…")
			})
			browse := ui.ButtonBase(c.Key("browse")).Label(locales.BotBrowse()).Height(30).Padding(0, 8).Gap(5).Center().Cursor(ui.CursorPointer).Children(func() {
				ui.Text(c, locales.BotBrowse()).FontSize(14).FontWeight(600).TextColor(pal.accent)
				ui.Icon(c, iconChevronRight).FontSize(13).TextColor(pal.accent)
			})
			if browse.Clicked() {
				w.startBotPicker()
			}
		})
	}
}

func (w *prefsWindow) usePickedTile(tile botTile) {
	w.botPicking = false
	if botNotes[tile.preset.id] != nil && tile.role.Prompt == tile.preset.prompt() {
		tile.role.Description = tile.note
	}
	w.copyRole(tile.name, tile.role)
}

func (w *prefsWindow) botSearchBox(c *ui.Context, query *string, page *int) {
	before := *query
	w.first(searchInput(c.Key("bot-search"), query, locales.BotSearch(), iconSearch).Label(locales.BotSearch()).Grow(1).MinWidth(180).MaxWidth(300).Height(36).Radius(9).Background(w.pal.text.Alpha(.04)))
	if *query != before {
		*page = 0
	}
}

func (w *prefsWindow) botTile(c *ui.Context, tile botTile, providers []agentProvider, picking bool) {
	pal := w.pal
	var card ui.Element
	if picking {
		card = ui.ButtonBase(c.Key(tile.key)).Column().Justify(ui.Start).AlignItems(ui.Stretch).Label(tile.name).Cursor(ui.CursorPointer)
		if card.Clicked() {
			w.botChoice = tile.key
		}
		card.Selected(tile.key == w.botChoice)
	} else {
		card = ui.Column(c.Key(tile.key))
	}
	card.Grow(1).Basis(0).MinWidth(0).Height(141).Padding(13).Gap(0).Radius(13).Border(1, pal.border).Background(pal.surface).Transition(hoverFade)
	selected := picking && tile.key == w.botChoice
	if selected {
		card.Background(pal.accent.Alpha(.07)).BorderColor(pal.accent)
	} else if card.Hovered() || card.FocusWithin() {
		card.Background(pal.accent.Alpha(.055)).BorderColor(pal.accent.Alpha(.55))
	}
	edit := func() {
		if tile.preset != nil {
			w.editPresetRole(tile.preset)
		} else {
			w.openNamedRole(tile.name, tile.role, true)
		}
	}
	card.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			var header ui.Element
			if picking {
				header = ui.Row(c)
			} else {
				header = ui.ButtonBase(c.Key("open")).Label(tile.name).Cursor(ui.CursorPointer)
				if header.Clicked() {
					edit()
				}
			}
			header.Grow(1).MinWidth(0).Height(38).Gap(12).Justify(ui.Start).AlignItems(ui.Center).Children(func() {
				icon := iconAgent
				if tile.preset != nil {
					icon = tile.preset.icon
				}
				botPortrait(c, pal, icon, tile.key, 36)
				ui.Text(c, tile.name).FontSize(16).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(tile.name)
			})
			if picking {
				ui.Icon(c, iconChevronRight).FontSize(14).TextColor(pal.muted).Shrink(0)
				return
			}
			w.botMore(c.Key("more"), tile.name).Menu(func(menu *ui.Menu) {
				if menu.Item(locales.PrefsRoleEdit()).Chosen() {
					edit()
				}
				if menu.Item(locales.PrefsRoleCopy()).Chosen() {
					w.copyRole(tile.name, tile.role)
				}
				if tile.preset == nil {
					if menu.Item(locales.PrefsRoleRemove()).Chosen() {
						w.removeNamedRole(tile.name)
					}
				} else if _, ok := w.m.s.AgentRolePresets[tile.preset.id]; ok && menu.Item(locales.PrefsRoleRestore()).Chosen() {
					w.resetRolePresets(tile.preset)
				}
			})
		})
		ui.Text(c, cmp.Or(tile.note, locales.PrefsRoleEmptyPrompt())).Margin(12, 0, 16, 0).FontSize(13).TextColor(pal.muted).SingleLine().Ellipsis("…").Tooltip(tile.role.Prompt)
		label, available := roleAgentLabel(providers, tile.role.Agent)
		if tile.role.Agent == "" {
			label = locales.BotDefault()
		} else if !available {
			label += " · " + locales.AgentRoleUnavailable()
		} else if tile.role.Model != "" {
			label += " · " + tile.role.Model
		}
		ink := pal.muted
		if selected {
			ink = pal.accent
		}
		ui.Text(c, label).SingleLine().Ellipsis("…").FontSize(13).FontWeight(500).TextColor(ink).Tooltip(label)
	})
}
