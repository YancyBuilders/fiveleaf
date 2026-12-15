package main

import (
	"slices"
	"strings"

	"fiveleaf/internal/settings"
)

func agentCapabilityAvailable() bool { return agentCapabilityEnabled }

func agentCommand(id string) bool {
	if agentCapabilityEnabled {
		return true
	}
	return !strings.HasPrefix(id, "agent.") && !agentCommandID(id)
}

func agentCommandID(id string) bool {
	switch id {
	case "view.agent", "view.agentPage", "agent.configure", "agent.addSelection", "agent.addFile",
		"agent.reviewChanges", "agent.addReview", "sel.copilotComplete", "git.copilotCommit":
		return true
	}
	return false
}

func settingsCategories() []string {
	if agentCapabilityEnabled {
		return settings.Categories
	}
	return slices.DeleteFunc(slices.Clone(settings.Categories), agentCategory)
}

func agentCategory(category string) bool {
	return category == settings.CatAgent || category == settings.CatBots || category == settings.CatBotGroup
}

func settingsGroupAvailable(group prefGroup) bool {
	return agentCapabilityEnabled || !slices.ContainsFunc(group.categories, agentCategory)
}

func settingsFieldAvailable(field settings.Field) bool {
	return agentCapabilityEnabled || !agentCategory(field.Category)
}

func pluginCategoryAvailable(category pluginCategory) bool {
	return agentCapabilityEnabled || category.id != "agents"
}
