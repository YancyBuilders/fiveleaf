package main

import (
	"fiveleaf/internal/settings"
	"github.com/egoist/mygo/ui"
)

func agentSettingsSection(key string) string {
	switch key {
	case "agentDefaultPermission", "agentSteps", "agentStepCollapse", "agentRecommendations", "agentCodeView", "agentUsage", "agentFilePreview", "agentSimulateTyping":
		return "agentChat"
	case "agentBusySend":
		return "agentInteraction"
	default:
		return "agentProviders"
	}
}

func (window *prefsWindow) agentSettingsCards(context *ui.Context, fields []settings.Field, scope *prefFolder) {
	for len(fields) > 0 {
		section := agentSettingsSection(fields[0].Key)
		end := 1
		for end < len(fields) && agentSettingsSection(fields[end].Key) == section {
			end++
		}
		window.sectionLabel(context, section, prefSection(section), 0)
		window.card(context, "prefs-card-"+section, func() {
			for index, field := range fields[:end] {
				if index > 0 {
					ui.Row(context.Key("prefs-rule-"+field.Key)).Height(1).Margin(0, 16).Background(window.pal.border).Shrink(0)
				}
				window.row(context, field, scope)
			}
		})
		fields = fields[end:]
	}
}

func (window *prefsWindow) agentSettingPicker(context *ui.Context, field settings.Field, labels []string, chosen string, apply func(any)) {
	palette := window.pal
	metrics := palette.metricsOr()
	button := window.first(window.settingsField(ui.ButtonBase(context).Label(prefTitle(field.Key)).Description(chosen))).
		MinWidth(94).MaxWidth(198).Padding(0, 10).Gap(12).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Transition(hoverFade).Background(palette.surfaceHover)
	if button.Hovered() || button.FocusVisible() {
		button.Background(palette.hover)
	}
	button.Children(func() {
		ui.Text(context, chosen).FontSize(metrics.textBody).TextColor(palette.text).MinWidth(0).Grow(1).Shrink(1).SingleLine().Ellipsis("…").Tooltip(chosen)
		ui.Icon(context, iconChevronDown).FontSize(13).TextColor(palette.muted).Shrink(0)
	})
	button.Menu(func(menu *ui.Menu) {
		for index, label := range labels {
			if menu.Item(label).Checked(chosen == label).Chosen() && index < len(field.Options) && label != chosen {
				apply(field.Options[index])
			}
		}
	})
}
