package main

import "fiveleaf/internal/settings"

func settingsCategories() []string { return settings.Categories }

func settingsGroupAvailable(prefGroup) bool { return true }

func settingsFieldAvailable(settings.Field) bool { return true }

func pluginCategoryAvailable(pluginCategory) bool { return true }
