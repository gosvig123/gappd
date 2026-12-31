package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/config"
)

// agentCatalog reads an installed agent's model catalog. Tests replace it.
var agentCatalog = ai.ListAgentModels

// findAgents finds the installed agent CLIs. Tests replace it.
var findAgents = ai.FindAgents

// stopSignalContext ends when the app stops this command. Every command that can start an agent
// needs it: an agent has its own process group, so it outlives a gappd that a signal kills.
func stopSignalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(cmdContext(), os.Interrupt, syscall.SIGTERM)
}

func newAIProvider(ctx context.Context, settings config.AI) (ai.Provider, error) {
	switch {
	case settings.Provider == config.ProviderLlamaCpp:
		return ai.NewOpenAICompat(settings.Endpoint, settings.Model), nil
	case config.IsAgentProvider(settings.Provider):
		provider, err := newAgentProvider(ctx, settings)
		if err != nil {
			return nil, err
		}
		return provider, nil
	default:
		return nil, fmt.Errorf("unsupported AI provider %q", settings.Provider)
	}
}

func newAgentProvider(ctx context.Context, settings config.AI) (*ai.AgentProvider, error) {
	catalog, err := installedAgentCatalog(ctx, settings)
	if err != nil {
		return nil, err
	}
	return agentProviderFrom(settings, catalog)
}

// installedAgentCatalog reads the saved agent's model catalog. A discovery
// failure fails the operation instead of guessing a model.
func installedAgentCatalog(ctx context.Context, settings config.AI) (ai.AgentCatalog, error) {
	catalog, err := agentCatalog(ctx, settings.Provider, settings.AgentExecutable)
	if err != nil {
		name := ai.AgentName(settings.Provider)
		return ai.AgentCatalog{}, fmt.Errorf("read installed %s model catalog: %w; update %s or open Settings", name, err, name)
	}
	return catalog, nil
}

func agentProviderFrom(settings config.AI, catalog ai.AgentCatalog) (*ai.AgentProvider, error) {
	model, effort := ai.SavedAgentChoice(settings, catalog)
	selection, err := ai.ResolveAgentSelection(settings.Provider, catalog, model, effort)
	if err != nil {
		return nil, err
	}
	return ai.NewAgentProvider(settings.Provider, settings.AgentExecutable, ai.WithDraftEffort(catalog, selection))
}
