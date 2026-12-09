package main

func (a *app) agentTargetAvailable(r *agentChat) bool {
	if r == nil {
		return false
	}
	for _, provider := range a.agentProviders() {
		if provider.id == r.provider && !provider.config.Disabled {
			return true
		}
	}
	return false
}
