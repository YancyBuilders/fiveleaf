package main

import (
	"strconv"
	"time"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func agentActivityElapsed(chat *agentChat) string {
	if chat == nil || chat.turnStarted.IsZero() {
		return ""
	}
	end := chat.turnFinished
	if end.IsZero() {
		end = time.Now()
	}
	elapsed := end.Sub(chat.turnStarted)
	if elapsed < 0 || elapsed > 24*time.Hour {
		return ""
	}
	if elapsed < time.Minute {
		return strconv.FormatFloat(elapsed.Seconds(), 'f', 1, 64) + "s"
	}
	return strconv.Itoa(int(elapsed.Minutes())) + "m" + strconv.Itoa(int(elapsed.Seconds())%60) + "s"
}

func (a *app) agentActivityLine(c *ui.Context, chat *agentChat) {
	if chat == nil || chat.err != "" || chat.sessionInUse || chat.authRequired {
		return
	}
	if !chat.busy && !chat.connecting && chat.contextLoading == 0 {
		return
	}
	p, m := a.pal, a.pal.metricsOr()
	status := locales.AgentWorking()
	ink := p.muted
	switch {
	case chat.connecting:
		status = locales.AgentConnecting()
	case chat.contextLoading > 0:
		status = locales.AgentLoadingContext()
	case chat.stopping:
		status = locales.AgentStopping()
	}
	if !chat.busy && !chat.connecting && chat.contextLoading == 0 {
		return
	}
	elapsed := agentActivityElapsed(chat)
	ui.Row(c.Key("agent-activity")).FillWidth().MinWidth(0).Gap(m.pad).AlignItems(ui.Center).
		Padding(0, m.inset).Label(status).Children(func() {
		if c.Preferences().ReduceMotion {
			ui.Box(c).Size(5, 5).Radius(3).Background(ink).Shrink(0)
		} else {
			ui.Spinner(c).Size(12, 12).TextColor(ink)
		}
		ui.Text(c, status).FontSize(m.textSmall).TextColor(ink).SingleLine().Shrink(0)
		if elapsed != "" {
			ui.Text(c, elapsed).FontSize(m.textSmall).FontFeatures("tnum").TextColor(p.faint).SingleLine().Shrink(0)
		}
	})
}

func (a *app) agentReconnectBanner(c *ui.Context, chat *agentChat) {
	if chat == nil || !chat.reconnecting {
		return
	}
	p, m := a.pal, a.pal.metricsOr()
	ui.Row(c.Key("agent-reconnect-banner")).FillWidth().MinWidth(0).Gap(m.gap).AlignItems(ui.Center).
		Padding(m.gap, m.inset).Background(p.modifiedFg.Alpha(0.10)).Role(ui.RoleStatus).Children(func() {
		ui.Spinner(c).Size(11, 11).TextColor(p.modifiedFg)
		ui.Text(c, locales.AgentConnecting()).FontSize(m.textSmall).TextColor(p.modifiedFg).SingleLine().MinWidth(0)
	})
}
