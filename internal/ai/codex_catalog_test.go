package ai

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gappd-dev/gappd/internal/config"
)

func catalogFixtures() []AgentModel {
	return []AgentModel{
		{ID: "fake-1-alder", DisplayName: "Fake-1-Alder", DefaultReasoningEffort: "medium", ReasoningEfforts: []string{"low", "medium", "high"}},
		{ID: "fake-1-birch", DisplayName: "Fake-1-Birch", DefaultReasoningEffort: "medium", ReasoningEfforts: []string{"low", "medium", "xhigh"}, IsDefault: true},
	}
}

func TestUnsetModelFollowsTheCatalogWhenEveryModelChanges(t *testing.T) {
	low := []string{"low", "medium"}
	catalogs := []struct {
		name   string
		models []AgentModel
		want   AgentSelection
	}{
		{"hinted family", []AgentModel{
			{ID: "fake-9-oak", ReasoningEfforts: low, IsDefault: true},
			{ID: "fake-8-" + codexDefaultHint.family, ReasoningEfforts: low},
			{ID: "fake-7-" + codexDefaultHint.family, ReasoningEfforts: low},
		}, AgentSelection{Model: "fake-8-" + codexDefaultHint.family, Effort: codexDefaultHint.effort}},
		{"no hinted family", []AgentModel{
			{ID: "fake-10-pine", ReasoningEfforts: low},
			{ID: "fake-10-yew", DefaultReasoningEffort: "gentle", ReasoningEfforts: []string{"brisk", "gentle"}, IsDefault: true},
		}, AgentSelection{Model: "fake-10-yew", Effort: "gentle"}},
		{"no default flag", []AgentModel{{ID: "other-1", ReasoningEfforts: []string{"brisk"}}, {ID: "other-2"}}, AgentSelection{Model: "other-1", Effort: "brisk"}},
		{"no efforts", []AgentModel{{ID: "plain"}}, AgentSelection{Model: "plain"}},
	}
	for _, test := range catalogs {
		t.Run(test.name, func(t *testing.T) {
			selection, err := resolveCodex(test.models, "", "")
			if err != nil || selection != test.want {
				t.Fatalf("resolveCodex() = %+v, %v; want %+v", selection, err, test.want)
			}
		})
	}
}

func TestResolveFailsWhenTheAgentListsNoModels(t *testing.T) {
	selection, err := resolveCodex(nil, "", "")
	if err == nil || selection.Model != "" || !strings.Contains(err.Error(), "lists no models") {
		t.Fatalf("resolveCodex() = %+v, %v", selection, err)
	}
}

func TestSavedFormerDefaultFollowsTheDefaultOnlyWhenRetired(t *testing.T) {
	former := formerDefaults[config.ProviderCodexExec]
	retired, err := resolveCodex(catalogFixtures(), former.Model, former.Effort)
	if err != nil || retired.Model != "fake-1-birch" {
		t.Fatalf("retired former default = %+v, %v; want the catalog default", retired, err)
	}
	listed := append(catalogFixtures(), AgentModel{ID: former.Model, ReasoningEfforts: []string{former.Effort}})
	kept, err := resolveCodex(listed, former.Model, former.Effort)
	if err != nil || kept.Model != former.Model {
		t.Fatalf("listed former default = %+v, %v; want it kept", kept, err)
	}
	if chosen, err := resolveCodex(catalogFixtures(), former.Model, "high"); err == nil {
		t.Fatalf("another effort means a deliberate choice, but it was replaced: %+v", chosen)
	}
	marked := config.AI{AgentModel: former.Model, AgentReasoningEffort: former.Effort, AgentModelChosen: true}
	if chosen, err := resolveSavedCodex(catalogFixtures(), marked); err == nil {
		t.Fatalf("a pair marked as chosen was replaced: %+v", chosen)
	}
}

func TestResolveDropsAnEffortTheModelDoesNotHave(t *testing.T) {
	selection, err := resolveCodex([]AgentModel{{ID: "plain"}}, "plain", "medium")
	if err != nil || selection != (AgentSelection{Model: "plain"}) {
		t.Fatalf("resolveCodex() = %+v, %v", selection, err)
	}
}

func TestResolveCodexSelectionKeepsExplicitModel(t *testing.T) {
	selection, err := resolveCodex(catalogFixtures(), "fake-1-birch", "xhigh")
	if err != nil || selection != (AgentSelection{Model: "fake-1-birch", Effort: "xhigh"}) {
		t.Fatalf("resolveCodex() = %+v, %v", selection, err)
	}
}

func TestResolveCodexSelectionUsesCatalogDefaultEffortForExplicitModel(t *testing.T) {
	models := catalogFixtures()
	models[1].DefaultReasoningEffort = "low"
	selection, err := resolveCodex(models, "fake-1-birch", "")
	if err != nil || selection != (AgentSelection{Model: "fake-1-birch", Effort: "low"}) {
		t.Fatalf("resolveCodex() = %+v, %v", selection, err)
	}
}

func TestResolveCodexSelectionRejectsUnavailableModel(t *testing.T) {
	selection, err := resolveCodex(catalogFixtures(), "fake-0-retired", "medium")
	if err == nil || selection.Model != "" || !strings.Contains(err.Error(), "does not offer your saved model") {
		t.Fatalf("resolveCodex() = %+v, %v", selection, err)
	}
}

func TestResolveCodexSelectionRejectsUnsupportedEffort(t *testing.T) {
	selection, err := resolveCodex(catalogFixtures(), "fake-1-birch", "ultra")
	if err == nil || selection.Model != "" || !strings.Contains(err.Error(), "does not support your saved reasoning effort") {
		t.Fatalf("resolveCodex() = %+v, %v", selection, err)
	}
}

func TestListCodexModelsReadsCatalogAndSkipsHiddenEntries(t *testing.T) {
	models, err := listCodexModels(context.Background(), codexCLI(fakeCatalogCodex(t, fakeCatalogScript)))
	if err != nil {
		t.Fatalf("ListCodexModels() error = %v", err)
	}
	if len(models) != 2 || models[0].ID != "fake-1-alder" || models[1].ID != "fake-1-cedar" {
		t.Fatalf("models = %+v", models)
	}
	if models[0].DefaultReasoningEffort != "medium" || strings.Join(models[0].ReasoningEfforts, ",") != "low,medium,high" {
		t.Fatalf("terra = %+v", models[0])
	}
}

func TestListCodexModelsFollowsPagination(t *testing.T) {
	models, err := listCodexModels(context.Background(), codexCLI(fakeCatalogCodex(t, fakeCatalogPagedScript)))
	if err != nil || len(models) != 2 || models[1].ID != "fake-1-birch" {
		t.Fatalf("ListCodexModels() = %+v, %v", models, err)
	}
}

func TestListCodexModelsFailsWithoutCatalogSupport(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 9\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	models, err := listCodexModels(context.Background(), codexCLI(executable))
	if err == nil || models != nil || !strings.Contains(err.Error(), "initialize Codex model catalog") {
		t.Fatalf("ListCodexModels() = %+v, %v", models, err)
	}
}

func TestListCodexModelsStopsWhenPageLimitExceeded(t *testing.T) {
	if codexCatalogMaxPages > 1000 {
		t.Skip("page limit too large to exercise")
	}
	executable := fakeCatalogCodex(t, fakeCatalogLoopScript)
	models, err := listCodexModels(context.Background(), codexCLI(executable))
	if err == nil || models != nil || !strings.Contains(err.Error(), "pages") {
		t.Fatalf("ListCodexModels() = %+v, %v", models, err)
	}
}

func TestListCodexModelsKillsStalledAppServer(t *testing.T) {
	previous := codexCatalogTimeout
	codexCatalogTimeout = 200 * time.Millisecond
	t.Cleanup(func() { codexCatalogTimeout = previous })
	executable := fakeCatalogCodex(t, "#!/bin/sh\nsleep 30\n")
	started := time.Now()
	models, err := listCodexModels(context.Background(), codexCLI(executable))
	if err == nil || models != nil || !strings.Contains(err.Error(), "timed out") || time.Since(started) > 5*time.Second {
		t.Fatalf("ListCodexModels() = %+v, %v after %s", models, err, time.Since(started))
	}
}

func fakeCatalogCodex(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

const fakeCatalogCatalogLine = `{"id":2,"result":{"data":[{"id":"fake-1-alder","model":"fake-1-alder","displayName":"Alder","defaultReasoningEffort":"medium","hidden":false,"isDefault":false,"supportedReasoningEfforts":[{"reasoningEffort":"low","description":"l"},{"reasoningEffort":"medium","description":"m"},{"reasoningEffort":"high","description":"h"}]},{"id":"hidden-model","model":"hidden-model","displayName":"Hidden","defaultReasoningEffort":"medium","hidden":true,"isDefault":false,"supportedReasoningEfforts":[{"reasoningEffort":"medium","description":"m"}]},{"id":"fake-1-cedar","model":"fake-1-cedar","displayName":"Cedar","defaultReasoningEffort":"low","hidden":false,"isDefault":false,"supportedReasoningEfforts":[{"reasoningEffort":"low","description":"l"}]}]}}`

var fakeCatalogScript = `#!/bin/sh
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*) printf '%s\n' '{"method":"ignored/notification"}' '{"id":1,"result":{}}' ;;
    *'"method":"model/list"'*) printf '%s\n' '` + fakeCatalogCatalogLine + `' ;;
  esac
done
`

var fakeCatalogPagedScript = `#!/bin/sh
page=0
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*) printf '%s\n' '{"id":1,"result":{}}' ;;
    *'"method":"model/list"'*)
      if [ "$page" = "0" ]; then
        page=1
        printf '%s\n' '{"id":2,"result":{"data":[{"id":"fake-1-alder","model":"fake-1-alder","displayName":"Alder","defaultReasoningEffort":"medium","hidden":false,"isDefault":false,"supportedReasoningEfforts":[{"reasoningEffort":"medium","description":"m"}]}],"nextCursor":"page-2"}}'
      else
        printf '%s\n' '{"id":2,"result":{"data":[{"id":"fake-1-birch","model":"fake-1-birch","displayName":"Fake-1-Birch","defaultReasoningEffort":"medium","hidden":false,"isDefault":false,"supportedReasoningEfforts":[{"reasoningEffort":"medium","description":"m"}]}],"nextCursor":null}}'
      fi
      ;;
  esac
done
`

var fakeCatalogLoopScript = `#!/bin/sh
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*) printf '%s\n' '{"id":1,"result":{}}' ;;
    *'"method":"model/list"'*) printf '%s\n' '{"id":2,"result":{"data":[],"nextCursor":"again"}}' ;;
  esac
done
`

// A dead child can be noticed while writing or while reading. Both paths must name the same
// step, so the reported failure does not depend on which syscall loses the race.
func TestCodexCatalogNamesTheStepWhenTheWriteFails(t *testing.T) {
	session, err := startCodexCatalog(codexCLI(fakeCatalogCodex(t, "#!/bin/sh\nexit 9\n")))
	if err != nil {
		t.Fatal(err)
	}
	defer session.close()
	if err := session.in.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = session.readModels()
	if err == nil || !strings.Contains(err.Error(), "initialize Codex model catalog") {
		t.Fatalf("readModels() error = %v", err)
	}
}

func TestCodexCatalogNamesTheStepWhenTheReadFails(t *testing.T) {
	session, err := startCodexCatalog(codexCLI(fakeCatalogCodex(t, "#!/bin/sh\nexit 9\n")))
	if err != nil {
		t.Fatal(err)
	}
	defer session.close()
	_, err = session.readModels()
	if err == nil || !strings.Contains(err.Error(), "initialize Codex model catalog") {
		t.Fatalf("readModels() error = %v", err)
	}
}

func resolveCodex(models []AgentModel, model, effort string) (AgentSelection, error) {
	return resolveSavedCodex(models, config.AI{AgentModel: model, AgentReasoningEffort: effort})
}

func codexCLI(executable string) cli {
	return newCLI(codexAgent{}, executable)
}

// resolveSavedCodex resolves a saved config the way every AI operation does.
func resolveSavedCodex(models []AgentModel, settings config.AI) (AgentSelection, error) {
	settings.Provider = config.ProviderCodexExec
	catalog := newAgentCatalog(models, codexDefaultHint)
	model, effort := SavedAgentChoice(settings, catalog)
	return ResolveAgentSelection(settings.Provider, catalog, model, effort)
}
