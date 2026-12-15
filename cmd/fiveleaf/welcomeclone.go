package main

import (
	"context"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"time"

	"fiveleaf/internal/bg"
	"fiveleaf/internal/git"
	"fiveleaf/locales"
)

func cloneDestination(address string) string {
	parsed := address
	if strings.HasPrefix(address, "git@") && !strings.Contains(address, "://") {
		host, repo, ok := strings.Cut(address, ":")
		if !ok {
			return ""
		}
		parsed = "ssh://" + host + "/" + repo
	}
	location, err := url.Parse(parsed)
	if err != nil || location.Hostname() == "" || location.RawQuery != "" || location.Fragment != "" || (location.Scheme != "https" && location.Scheme != "ssh") {
		return ""
	}
	if location.User != nil && (location.Scheme != "ssh" || location.User.String() != "git") {
		return ""
	}
	name := strings.TrimSuffix(path.Base(location.Path), ".git")
	if name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:\x00\r\n") {
		return ""
	}
	return name
}

func (a *app) askClone() {
	a.prompt = &prompt{title: locales.WelcomeClone(), hint: locales.WelcomeCloneHint(), done: func(value string) string {
		address := strings.TrimSpace(value)
		name := cloneDestination(address)
		if name == "" {
			return locales.WelcomeCloneHint()
		}
		a.post(func() {
			a.host.openFolder(func(parent string) {
				if parent == "" || a.loadsClosed || a.cloning {
					return
				}
				a.cloning = true
				a.invalidate()
				destination := filepath.Join(parent, name)
				bg.Go(func() {
					defer recoverCrash()
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
					defer cancel()
					err := git.CloneRepository(ctx, parent, address, destination)
					a.post(func() {
						a.cloning = false
						if a.loadsClosed {
							return
						}
						if err != nil {
							a.fail("%s", locales.WelcomeCloneFailed())
							return
						}
						a.host.newWindow(destination)
					})
				})
			})
		})
		return ""
	}}
}
