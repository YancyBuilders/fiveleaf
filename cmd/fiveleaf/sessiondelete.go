package main

import (
	"slices"
	"time"

	"fiveleaf/internal/agents"
	"fiveleaf/locales"
)

func (a *app) trashSessionRecord(record agents.Session) {
	a.placeLive(time.Now())
	if a.sessionRecordInUse(record) {
		a.tell(note{message: locales.SessionsHistoryInUse()})
		return
	}
	path, err := record.HistoryTrashPath()
	if err == nil {
		err = a.host.trash(path)
	}
	if err != nil {
		a.fail("%s", locales.FailMoveTo(record.Label(), trashName(), err.Error()))
		a.readSessionsNow()
		return
	}
	for _, project := range a.projects() {
		project.forgetSessionRecord(record.Key())
	}
}

func (a *app) sessionRecordInUse(record agents.Session) bool {
	key := liveKey(record.Harness, record.ID)
	if _, running := a.sessions.running[key]; running {
		return true
	}
	if opened := a.sessions.open[key].t; opened != nil && opened.term != nil {
		select {
		case <-opened.term.Done():
		default:
			return true
		}
	}
	for _, project := range a.projects() {
		for _, chat := range project.allAgentChats() {
			if chat.client != nil && chat.sessionID == record.ID ||
				chat.requestInFlight() && chat.continuation != nil && chat.continuation.resume && chat.continuation.source.Key() == record.Key() {
				return true
			}
		}
	}
	return false
}

func (a *app) removeSessionRecord(record agents.Session) {
	key := record.Key()
	hidden := a.settings.RemovedAgentSessions
	if hidden == nil {
		hidden = make(map[string]bool)
		a.settings.RemovedAgentSessions = hidden
	}
	hidden[key] = true
	a.settings.Changed()
	for _, project := range a.projects() {
		project.forgetSessionRecord(key)
	}
	a.tell(note{message: locales.SessionsRemovedFromHistory(record.Label()), label: locales.ButtonUndo(), action: func() {
		delete(a.settings.RemovedAgentSessions, key)
		a.settings.Changed()
		for _, project := range a.projects() {
			project.readSessionsNow()
		}
	}})
}

func (a *app) forgetSessionRecord(key string) {
	state := &a.sessions
	state.sessions = slices.DeleteFunc(state.sessions, func(record agents.Session) bool { return record.Key() == key })
	state.version++
	a.readSessionsNow()
}
