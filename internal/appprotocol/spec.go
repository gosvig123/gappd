package appprotocol

import (
	"reflect"

	"github.com/gappd-dev/gappd/internal/meetingprocessing"
	"github.com/gappd-dev/gappd/internal/recording"
)

type CommandMode string

const (
	CommandModeRequest CommandMode = "request"
	CommandModeStream  CommandMode = "stream"
)

type EmptyInput struct{}

type MeetingShowInput struct {
	ID string `json:"id"`
}

// SetCalendarTitleInput names a Meeting after its linked Calendar event. An empty title unlinks it;
// Fallback then names a Meeting that has no AI title.
type SetCalendarTitleInput struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Fallback string `json:"fallback,omitempty"`
}

type MeetingLanguageInput struct {
	ID       string `json:"id"`
	Language string `json:"language"`
}

type MeetingDeleteInput struct {
	ID string `json:"id"`
}

type ConfigUseManagedLocalAIInput struct {
	Endpoint    string   `json:"endpoint"`
	Model       string   `json:"model"`
	Temperature *float64 `json:"temperature,omitempty"`
}

type ConfigUseAgentInput struct {
	Agent           string `json:"agent"`
	Executable      string `json:"executable"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoningEffort"`
}

type ConfigAgentModelsInput struct {
	Agent      string `json:"agent"`
	Executable string `json:"executable"`
}

type AgentModelInfo struct {
	ID                     string   `json:"id"`
	DisplayName            string   `json:"displayName"`
	DefaultReasoningEffort string   `json:"defaultReasoningEffort"`
	ReasoningEfforts       []string `json:"reasoningEfforts"`
	IsDefault              bool     `json:"isDefault"`
}

type AgentModelsResponse struct {
	Models                 []AgentModelInfo `json:"models"`
	DefaultModel           string           `json:"defaultModel"`
	DefaultReasoningEffort string           `json:"defaultReasoningEffort"`
}
type ProcessingDrainInput struct {
	Capability meetingprocessing.Capability `json:"capability"`
	// Drafts writes NotesDraftEvent lines before the result.
	Drafts bool `json:"drafts,omitempty"`
	// ReadyBefore is an RFC 3339 time. The drain skips Meetings whose processing changed after it.
	ReadyBefore string `json:"readyBefore,omitempty"`
}

type RecordStartInput struct {
	Title                string `json:"title"`
	TitleSource          string `json:"titleSource,omitempty"`
	Device               string `json:"device"`
	Mode                 string `json:"mode"`
	Language             string `json:"language"`
	SpeakerLabelsEnabled *bool  `json:"speakerLabelsEnabled,omitempty"`
	ScreenVideoEnabled   *bool  `json:"screenVideoEnabled,omitempty"`
}

type CommandArg struct {
	Literal  string
	Field    string
	Flag     string
	Optional bool
}

type CommandSpec struct {
	ID       string
	Mode     CommandMode
	Input    reflect.Type
	Output   reflect.Type
	Event    reflect.Type
	Args     []CommandArg
	Env      []string
	Terminal []recording.EventName
}

var Commands = []CommandSpec{
	{ID: "meetings.times", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[MeetingTimesResponse](), Args: literalArgs("app", "meetings", "times", "--json")},
	{ID: "meetings.people", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[PeopleResponse](), Args: literalArgs("app", "meetings", "people", "--json")},
	{ID: "meetings.updatePerson", Mode: CommandModeRequest, Input: typeOf[UpdatePersonInput](), Output: typeOf[PeopleResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("update-person"), field("id"), flag("name", "name", false), flag("email", "email", true), lit("--json")}},
	{ID: "meetings.mergePeople", Mode: CommandModeRequest, Input: typeOf[MergePeopleInput](), Output: typeOf[PeopleResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("merge-people"), field("keepId"), flag("merge-id", "mergeId", false), flag("name", "name", false), flag("email", "email", true), lit("--json")}},
	{ID: "meetings.personActionItems", Mode: CommandModeRequest, Input: typeOf[PersonActionItemsInput](), Output: typeOf[PersonActionItemsResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("person-action-items"), field("id"), lit("--json")}},
	{ID: "meetings.actionItems", Mode: CommandModeRequest, Input: typeOf[MeetingActionItemsInput](), Output: typeOf[MeetingActionItemsResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("action-items"), field("id"), lit("--json")}},
	{ID: "meetings.personFacts", Mode: CommandModeRequest, Input: typeOf[PersonFactsInput](), Output: typeOf[PersonFactsResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("person-facts"), field("id"), lit("--json")}},
	{ID: "meetings.hidePersonFact", Mode: CommandModeRequest, Input: typeOf[HidePersonFactInput](), Output: typeOf[PersonFactsResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("hide-person-fact"), field("id"), flag("fact", "fact", false), flag("hidden", "hidden", false), lit("--json")}},
	{ID: "meetings.queuePersonFacts", Mode: CommandModeRequest, Input: typeOf[QueuePersonFactsInput](), Output: typeOf[PersonFactsResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("queue-person-facts"), field("id"), lit("--json")}},
	{ID: "meetings.personSummary", Mode: CommandModeRequest, Input: typeOf[PersonSummaryInput](), Output: typeOf[PersonSummaryResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("person-summary"), field("id"), flag("write", "write", true), lit("--json")}},
	{ID: "meetings.extractPersonFacts", Mode: CommandModeRequest, Input: typeOf[ExtractPersonFactsInput](), Output: typeOf[ExtractPersonFactsResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("extract-person-facts"), flag("meeting", "meeting", true), flag("count", "count", true), lit("--json")}},
	{ID: "meetings.importPeople", Mode: CommandModeRequest, Input: typeOf[ImportPeopleInput](), Output: typeOf[ImportPeopleResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("import-people"), flag("contacts", "contacts", false), lit("--json")}},
	{ID: "meetings.assignSpeaker", Mode: CommandModeRequest, Input: typeOf[AssignSpeakerInput](), Output: typeOf[MeetingResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("assign-speaker"), field("id"), flag("speaker-key", "speakerKey", false), flag("person-id", "personId", true), flag("name", "name", true), flag("email", "email", true), lit("--json")}},
	{ID: "meetings.videoAsset", Mode: CommandModeRequest, Input: typeOf[MeetingShowInput](), Output: typeOf[VideoAssetResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("video-asset"), field("id"), lit("--json")}},
	{ID: "meetings.compactStorage", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[CompactStorageResponse](), Args: literalArgs("app", "meetings", "compact-storage", "--json"), Env: []string{"GAPPD_FFMPEG_PATH"}},
	{ID: "meetings.speakerClip", Mode: CommandModeRequest, Input: typeOf[SpeakerClipInput](), Output: typeOf[SpeakerClipResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("speaker-clip"), field("id"), flag("speaker-key", "speakerKey", false), flag("index", "index", true), lit("--json")}},
	{ID: "devices.list", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[DevicesResponse](), Args: literalArgs("app", "devices", "--json")},
	{ID: "meetings.list", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[MeetingsResponse](), Args: literalArgs("app", "meetings", "list", "--json")},
	{ID: "meetings.search", Mode: CommandModeRequest, Input: typeOf[MeetingSearchInput](), Output: typeOf[MeetingSearchResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("search"), flag("query", "query", false), lit("--json")}},
	{ID: "meetings.show", Mode: CommandModeRequest, Input: typeOf[MeetingShowInput](), Output: typeOf[MeetingResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("show"), field("id"), lit("--json")}},
	{ID: "meetings.retryDiarization", Mode: CommandModeRequest, Input: typeOf[MeetingShowInput](), Output: typeOf[MeetingResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("retry-diarization"), field("id"), lit("--json")}},
	{ID: "meetings.retryNotes", Mode: CommandModeRequest, Input: typeOf[MeetingShowInput](), Output: typeOf[MeetingResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("retry-notes"), field("id"), lit("--json")}},
	{ID: "meetings.setCalendarTitle", Mode: CommandModeRequest, Input: typeOf[SetCalendarTitleInput](), Output: typeOf[MeetingResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("set-calendar-title"), field("id"), flag("title", "title", true), flag("fallback", "fallback", true), lit("--json")}},
	{ID: "meetings.setLanguage", Mode: CommandModeRequest, Input: typeOf[MeetingLanguageInput](), Output: typeOf[MeetingResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("set-language"), field("id"), flag("language", "language", false), lit("--json")}},
	{ID: "meetings.delete", Mode: CommandModeRequest, Input: typeOf[MeetingDeleteInput](), Output: typeOf[MeetingDeleteResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("delete"), field("id"), lit("--json")}},
	{ID: "config.show", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[ConfigResponse](), Args: literalArgs("app", "config", "show", "--json")},
	{ID: "config.aiStatus", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[AIStatusResponse](), Args: literalArgs("app", "config", "ai-status", "--json")},
	{ID: "config.findAgents", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[AgentFindResponse](), Args: literalArgs("app", "config", "find-agents", "--json")},
	{ID: "config.agentModels", Mode: CommandModeRequest, Input: typeOf[ConfigAgentModelsInput](), Output: typeOf[AgentModelsResponse](), Args: []CommandArg{lit("app"), lit("config"), lit("agent-models"), flag("agent", "agent", false), flag("executable", "executable", true), lit("--json")}},
	{ID: "config.useManagedLocalAI", Mode: CommandModeRequest, Input: typeOf[ConfigUseManagedLocalAIInput](), Output: typeOf[ConfigResponse](), Args: []CommandArg{lit("app"), lit("config"), lit("use-managed-local-ai"), flag("endpoint", "endpoint", false), flag("model", "model", false), flag("temperature", "temperature", true)}},
	{ID: "config.useAgent", Mode: CommandModeRequest, Input: typeOf[ConfigUseAgentInput](), Output: typeOf[ConfigResponse](), Args: []CommandArg{lit("app"), lit("config"), lit("use-agent"), flag("agent", "agent", false), flag("executable", "executable", false), flag("model", "model", false), flag("reasoning-effort", "reasoningEffort", false)}},
	{ID: "processing.pending", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[ProcessingPendingResponse](), Args: literalArgs("app", "processing", "pending", "--json")},
	{ID: "processing.drain", Mode: CommandModeRequest, Input: typeOf[ProcessingDrainInput](), Output: typeOf[ProcessingDrainResponse](), Event: typeOf[NotesDraftEvent](), Args: []CommandArg{lit("app"), lit("processing"), lit("drain"), flag("capability", "capability", false), flag("drafts", "drafts", true), flag("ready-before", "readyBefore", true), lit("--json")}, Env: []string{"GAPPD_DIARIZER_BIN", "GAPPD_DIARIZATION_MODELS"}},
	{ID: "record.recoverStale", Mode: CommandModeRequest, Input: typeOf[EmptyInput](), Output: typeOf[RecoverStaleRecordingsResponse](), Args: literalArgs("app", "record", "recover-stale", "--json")},
	{ID: "record.start", Mode: CommandModeStream, Input: typeOf[RecordStartInput](), Event: typeOf[RecordingEvent](), Args: []CommandArg{lit("app"), lit("record"), lit("start"), flag("title", "title", false), flag("title-source", "titleSource", true), flag("device", "device", false), flag("mode", "mode", false), flag("language", "language", false), flag("speaker-labels-enabled", "speakerLabelsEnabled", true), flag("screen-video-enabled", "screenVideoEnabled", true)}, Env: []string{"GAPPD_CAPTURE_HELPER_PATH"}, Terminal: []recording.EventName{recording.EventCaptured, recording.EventFailed}},
	{ID: "meetings.voiceTargets", Mode: CommandModeRequest, Input: typeOf[VoiceTargetsInput](), Output: typeOf[VoiceTargetsResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("voice-targets"), flag("after", "after", false), lit("--json")}},
	{ID: "meetings.agenda", Mode: CommandModeRequest, Input: typeOf[AgendaInput](), Output: typeOf[AgendaResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("agenda"), flag("event", "event", false), flag("linked", "linked", false), lit("--json")}},
	{ID: "meetings.recognizeSpeakers", Mode: CommandModeRequest, Input: typeOf[RecognizeSpeakersInput](), Output: typeOf[MeetingResponse](), Args: []CommandArg{lit("app"), lit("meetings"), lit("recognize-speakers"), field("id"), flag("revision", "revision", false), flag("emails", "emails", false), flag("calendar", "calendar", false), lit("--json")}},
}

func StreamCommands() []CommandSpec {
	return commandsWithMode(CommandModeStream)
}

func commandsWithMode(mode CommandMode) []CommandSpec {
	var out []CommandSpec
	for _, command := range Commands {
		if command.Mode == mode {
			out = append(out, command)
		}
	}
	return out
}

func typeOf[T any]() reflect.Type {
	return reflect.TypeOf((*T)(nil)).Elem()
}

func literalArgs(values ...string) []CommandArg {
	args := make([]CommandArg, len(values))
	for i, value := range values {
		args[i] = lit(value)
	}
	return args
}

func lit(value string) CommandArg {
	return CommandArg{Literal: value}
}

func field(name string) CommandArg {
	return CommandArg{Field: name}
}

func flag(name, field string, optional bool) CommandArg {
	return CommandArg{Flag: name, Field: field, Optional: optional}
}
