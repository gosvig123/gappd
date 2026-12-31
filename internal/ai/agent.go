package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/gappd-dev/gappd/internal/config"
)

// agent is one installed AI agent CLI that Gappd runs headless to make
// Meeting notes. Each agent lives in its own file; add one to agentIDs and
// agentFor to support another CLI.
type agent interface {
	name() string
	// command is the executable name a login shell finds on PATH.
	command() string
	// installPaths are where the agent's installers put the executable.
	installPaths(home string) []string
	// envNames are extra environment variables the agent may read.
	envNames() []string
	// checkCLI reports whether this install supports every flag Gappd uses.
	checkCLI(ctx context.Context, c cli, selection AgentSelection) error
	// checkSignIn reports whether the agent can reach a model without user action.
	checkSignIn(ctx context.Context, c cli) error
	catalog(ctx context.Context, c cli) (AgentCatalog, error)
	// complete returns the final answer. A non-empty schema asks for JSON that matches it.
	complete(ctx context.Context, c cli, selection AgentSelection, req CompletionRequest, schema json.RawMessage) ([]byte, error)
	// streamText reports the answer so far each time the model adds text to it.
	streamText(ctx context.Context, c cli, selection AgentSelection, req CompletionRequest, onText func(string)) error
}

// agentIDs lists the supported agents in the order the app shows them.
var agentIDs = []string{config.ProviderCodexExec, config.ProviderClaudeCode, config.ProviderPiAgent}

func agentFor(id string) (agent, error) {
	switch id {
	case config.ProviderCodexExec:
		return codexAgent{}, nil
	case config.ProviderClaudeCode:
		return claudeCodeAgent{}, nil
	case config.ProviderPiAgent:
		return piAgent{}, nil
	default:
		return nil, fmt.Errorf("unsupported agent %q (supported: %s)", id, strings.Join(agentIDs, ", "))
	}
}

// AgentModel is one selectable model from an installed agent's model catalog.
type AgentModel struct {
	ID                     string
	DisplayName            string
	DefaultReasoningEffort string
	// ReasoningEfforts is empty when the model has no reasoning effort setting.
	ReasoningEfforts []string
	IsDefault        bool
	// ContextTokens is the model's context window, or 0 when the catalog does not say.
	ContextTokens int
	// ResolvedID is the exact model behind an alias, when the agent tells it.
	ResolvedID string
}

// AgentCatalog is the installed agent's model catalog and the pair Gappd uses
// when no model was saved. The pair always comes from Models.
type AgentCatalog struct {
	Models                 []AgentModel
	DefaultModel           string
	DefaultReasoningEffort string
}

// AgentSelection is the resolved model and reasoning effort for agent calls.
type AgentSelection struct {
	Model  string
	Effort string
	// DraftEffort is the effort for draft notes; empty means Effort. See WithDraftEffort.
	DraftEffort string
	// ContextTokens comes from the catalog and sizes transcript chunks; 0 when unknown.
	ContextTokens int
}

// ListAgentModels reads the installed agent's model catalog.
func ListAgentModels(ctx context.Context, id, executable string) (AgentCatalog, error) {
	a, err := agentFor(id)
	if err != nil {
		return AgentCatalog{}, err
	}
	if err := validateExecutable(a.name(), executable); err != nil {
		return AgentCatalog{}, err
	}
	if err := ctx.Err(); err != nil {
		return AgentCatalog{}, err
	}
	return a.catalog(ctx, newCLI(a, executable))
}

// defaultHint is what Gappd prefers for notes, which need speed more than
// depth. It is only a hint: newAgentCatalog finds a default without it.
type defaultHint struct {
	// family is a word in the model ID that outlives versions, such as "sonnet".
	family string
	effort string
}

// newAgentCatalog picks the default from the models that this install lists
// now: the first one in the hinted family, else the agent's own default, else
// the first model. Agents list newer models first.
func newAgentCatalog(models []AgentModel, hint defaultHint) AgentCatalog {
	catalog := AgentCatalog{Models: models}
	if len(models) == 0 {
		return catalog
	}
	selected := &models[0]
	for index := range models {
		if models[index].IsDefault {
			selected = &models[index]
			break
		}
	}
	for index := range models {
		if inFamily(models[index].ID, hint.family) {
			selected = &models[index]
			break
		}
	}
	catalog.DefaultModel = selected.ID
	catalog.DefaultReasoningEffort = defaultEffort(selected, hint.effort)
	return catalog
}

func inFamily(id, family string) bool {
	words := strings.FieldsFunc(id, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return family != "" && slices.Contains(words, family)
}

func defaultEffort(model *AgentModel, preferred string) string {
	for _, effort := range []string{preferred, model.DefaultReasoningEffort} {
		if effort != "" && slices.Contains(model.ReasoningEfforts, effort) {
			return effort
		}
	}
	if len(model.ReasoningEfforts) > 0 {
		return model.ReasoningEfforts[0]
	}
	return ""
}

// formerDefaults are the exact pairs that Gappd saved until December 2026 when
// the user accepted the default. The default is no longer saved as a name, so
// this list never grows.
var formerDefaults = map[string]AgentSelection{
	config.ProviderCodexExec:  {Model: "gpt-5.6-terra", Effort: "medium"},
	config.ProviderClaudeCode: {Model: "sonnet", Effort: "medium"},
}

// IsFormerDefault reports whether a pair is one that Gappd once saved for users
// who accepted the default.
func IsFormerDefault(id, model, effort string) bool {
	former, known := formerDefaults[id]
	return known && model == former.Model && effort == former.Effort
}

// SavedAgentChoice reads the model and effort that a saved config means now, or
// two empty strings when the user follows the default. A former default pair
// that the install no longer lists follows it too, unless the config marks the
// pair as chosen. A saved effort means nothing for a model without effort levels.
func SavedAgentChoice(settings config.AI, catalog AgentCatalog) (string, string) {
	model, effort := strings.TrimSpace(settings.AgentModel), strings.ToLower(strings.TrimSpace(settings.AgentReasoningEffort))
	if model == "" {
		return "", ""
	}
	listed := findAgentModel(catalog.Models, model)
	if listed == nil && !settings.AgentModelChosen && IsFormerDefault(settings.Provider, model, effort) {
		return "", ""
	}
	if listed != nil && len(listed.ReasoningEfforts) == 0 {
		return model, ""
	}
	return model, effort
}

// ResolveAgentSelection maps a model choice onto the installed catalog.
// An unset model resolves to the catalog default pair. An explicit model keeps
// its saved effort, or uses the model's default effort when none was saved. A
// chosen model or effort that the catalog does not list is an error, never a
// silent fallback.
func ResolveAgentSelection(id string, catalog AgentCatalog, chosenModel, chosenEffort string) (AgentSelection, error) {
	name := AgentName(id)
	model, effort := strings.TrimSpace(chosenModel), strings.ToLower(strings.TrimSpace(chosenEffort))
	if model == "" {
		model, effort = catalog.DefaultModel, catalog.DefaultReasoningEffort
	}
	if model == "" {
		return AgentSelection{}, fmt.Errorf("%s on this Mac lists no models; update %s or sign in again", name, name)
	}
	selected := findAgentModel(catalog.Models, model)
	if selected == nil {
		return AgentSelection{}, fmt.Errorf("%s on this Mac does not offer your saved model %s. Use the default model or choose another one in Settings", name, model)
	}
	if effort == "" {
		return AgentSelection{Model: model, Effort: defaultEffort(selected, ""), ContextTokens: selected.ContextTokens}, nil
	}
	if !slices.Contains(selected.ReasoningEfforts, effort) {
		return AgentSelection{}, fmt.Errorf("%s model %s does not support your saved reasoning effort %q; choose a supported effort in Settings", name, model, effort)
	}
	return AgentSelection{Model: model, Effort: effort, ContextTokens: selected.ContextTokens}, nil
}

// findAgentModel finds a model by its listed ID, else by the exact model that a
// listed alias runs now.
func findAgentModel(models []AgentModel, id string) *AgentModel {
	for index := range models {
		if models[index].ID == id {
			return &models[index]
		}
	}
	for index := range models {
		if resolved := models[index].ResolvedID; resolved != "" && withoutVariant(resolved) == withoutVariant(id) {
			return &models[index]
		}
	}
	return nil
}

// withoutVariant drops a suffix such as "[1m]", which names a context size of
// the same model.
func withoutVariant(id string) string {
	name, _, _ := strings.Cut(id, "[")
	return name
}

// WithSavedModel adds the saved name to a catalog that lists the same model
// under another name, so the app can show it as available.
func (c AgentCatalog) WithSavedModel(saved string) AgentCatalog {
	saved = strings.TrimSpace(saved)
	listed := findAgentModel(c.Models, saved)
	if saved == "" || listed == nil || listed.ID == saved {
		return c
	}
	named := *listed
	named.ID, named.IsDefault = saved, false
	c.Models = append(slices.Clone(c.Models), named)
	return c
}

// AgentName is the display name of an agent provider, such as "Claude Code".
func AgentName(id string) string {
	if a, err := agentFor(id); err == nil {
		return a.name()
	}
	return id
}

// AgentProvider makes completions with one installed agent CLI, one model, and
// one reasoning effort.
type AgentProvider struct {
	agent     agent
	cli       cli
	selection AgentSelection
}

func NewAgentProvider(id, executable string, selection AgentSelection) (*AgentProvider, error) {
	a, err := agentFor(id)
	if err != nil {
		return nil, err
	}
	return &AgentProvider{agent: a, cli: newCLI(a, executable), selection: selection}, nil
}

// Selection reports the model and reasoning effort used for every completion.
func (p *AgentProvider) Selection() AgentSelection {
	return p.selection
}

func (p *AgentProvider) transcriptChunkChars() int {
	return agentChunkChars(p.selection.ContextTokens)
}

func (p *AgentProvider) Complete(ctx context.Context, req CompletionRequest) (string, error) {
	output, err := p.agent.complete(ctx, p.cli, p.selection, req, nil)
	if err != nil {
		return "", err
	}
	if len(output) == 0 {
		return "", fmt.Errorf("%s returned empty text", p.agent.name())
	}
	return string(output), nil
}

func (p *AgentProvider) CompleteJSON(ctx context.Context, req CompletionRequest) (json.RawMessage, error) {
	if len(req.JSONSchema) == 0 || !json.Valid(req.JSONSchema) {
		return nil, fmt.Errorf("%s completion requires valid JSON schema", p.agent.name())
	}
	output, err := p.agent.complete(ctx, p.cli, p.selection, req, req.JSONSchema)
	if err != nil {
		return nil, err
	}
	if !json.Valid(output) {
		return nil, fmt.Errorf("%s returned invalid JSON", p.agent.name())
	}
	return json.RawMessage(output), nil
}

// Available checks the executable, its version, its flags, and its sign-in.
func (p *AgentProvider) Available(ctx context.Context) error {
	name := p.agent.name()
	if err := validateExecutable(name, p.cli.executable); err != nil {
		return err
	}
	if _, err := p.cli.probe(ctx, "--version"); err != nil {
		return fmt.Errorf("run %s --version: %w", name, err)
	}
	if err := p.agent.checkCLI(ctx, p.cli, p.selection); err != nil {
		return err
	}
	return p.agent.checkSignIn(ctx, p.cli)
}

// requireFlags reports the first flag that help text does not mention.
func requireFlags(name, help string, flags ...string) error {
	for _, flag := range flags {
		if !strings.Contains(help, flag) {
			return fmt.Errorf("%s executable lacks required %s capability; current %s CLI/update required", name, flag, name)
		}
	}
	return nil
}
