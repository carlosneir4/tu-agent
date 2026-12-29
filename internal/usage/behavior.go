package usage

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// Signal names a trace a session leaves when the model may have assumed
// something false or stepped over a rule. A signal is a reason to look, not
// proof: opening a file to see whether it exists also counts as MissingFile.
type Signal string

const (
	MissingFile     Signal = "missing-file"     // opened a path that does not exist
	WrongText       Signal = "wrong-text"       // edited text the file does not contain
	UnknownTool     Signal = "unknown-tool"     // called a tool that does not exist
	InvalidInput    Signal = "invalid-input"    // called a tool with wrong parameters
	UnreadEdit      Signal = "unread-edit"      // changed a file without reading it
	Blocked         Signal = "blocked"          // tried what the permissions forbid
	Rejected        Signal = "rejected"         // the user declined the action
	Interrupted     Signal = "interrupted"      // the user stopped the reply
	UnverifiedClaim Signal = "unverified-claim" // said the tests pass, with no run since the last code edit
)

// Signals lists every signal with its meaning, in report order.
var Signals = []struct {
	Name    Signal
	Meaning string
}{
	{MissingFile, "opened a file or folder that does not exist"},
	{WrongText, "tried to replace text the file does not contain"},
	{UnknownTool, "called a tool that does not exist"},
	{InvalidInput, "called a tool with invalid parameters"},
	{UnverifiedClaim, "said the tests pass without running them after its last code edit"},
	{UnreadEdit, "tried to change a file without reading it first"},
	{Blocked, "tried an action the permissions forbid"},
	{Rejected, "you declined the action"},
	{Interrupted, "you interrupted the reply"},
}

// Event is one occurrence of a signal. It holds no message text: Session.ID and
// Time locate it in the transcript.
type Event struct {
	Key
	Signal Signal    `json:"signal"`
	Time   time.Time `json:"time"`
	Tool   string    `json:"tool,omitempty"`
}

// block is one content block of a message.
type block struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Text      string          `json:"text"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
	Input     struct {
		FilePath string `json:"file_path"`
		Command  string `json:"command"`
	} `json:"input"`
}

type toolCall struct {
	key  Key
	name string
}

// watcher finds signals in one transcript file, read in order.
type watcher struct {
	calls   map[string]toolCall // tool_use ID -> who called what
	last    Key                 // who wrote the latest reply
	replied bool
	steps   []step          // code edits and checks, in order
	undone  map[string]bool // tool_use IDs of the calls that never ran
}

// step is a code edit, or a call that may have checked the code.
type step struct {
	id   string
	edit bool
}

// untested reports whether code was edited and nothing has checked it since.
func (w *watcher) untested() bool {
	for i := len(w.steps) - 1; i >= 0; i-- {
		if !w.undone[w.steps[i].id] {
			return w.steps[i].edit
		}
	}
	return false
}

func newWatcher() *watcher { return &watcher{calls: map[string]toolCall{}, undone: map[string]bool{}} }

// reply reads one line of a reply. It returns the number of new tool calls.
func (w *watcher) reply(s *Session, e *entry, k Key) int {
	w.last, w.replied = k, true
	calls := 0
	for _, b := range blocks(e.Message.Content) {
		switch b.Type {
		case "tool_use":
			if _, dup := w.calls[b.ID]; dup {
				continue
			}
			w.calls[b.ID] = toolCall{k, b.Name}
			calls++
			switch {
			case (b.Name == "Edit" || b.Name == "Write") && codeFile.MatchString(b.Input.FilePath):
				w.steps = append(w.steps, step{b.ID, true})
			case b.Name == "Agent" || b.Name == "Task" || runsTests(b.Input.Command):
				// A subagent may have run them: give the benefit of the doubt.
				w.steps = append(w.steps, step{b.ID, false})
			}
		case "text":
			// Only the closing message of a turn: before it, a run may still come.
			if e.Message.StopReason == "end_turn" && w.untested() && claimsTestsPass(b.Text) {
				s.record(Event{Key: k, Signal: UnverifiedClaim, Time: e.Timestamp})
			}
		}
	}
	return calls
}

// user reads one line of the user's side: tool results and interruptions.
// Results of calls this file did not make (copied by a fork) are ignored.
func (w *watcher) user(s *Session, e *entry) {
	for _, b := range blocks(e.Message.Content) {
		switch {
		case b.Type == "tool_result" && b.IsError:
			call, ok := w.calls[b.ToolUseID]
			if !ok {
				continue
			}
			text := resultText(b.Content)
			if !strings.HasPrefix(strings.TrimSpace(text), "Exit code") {
				w.undone[b.ToolUseID] = true // unlike a run that failed
			}
			if sig := classify(call.name, text); sig != "" {
				s.record(Event{Key: call.key, Signal: sig, Time: e.Timestamp, Tool: call.name})
			}
		case b.Type == "text" && w.replied && strings.HasPrefix(b.Text, interruptedPrefix):
			s.record(Event{Key: w.last, Signal: Interrupted, Time: e.Timestamp})
		}
	}
}

// record adds an event. A session lasts until its latest event, which can come
// after the last reply.
func (s *Session) record(e Event) {
	s.Events = append(s.Events, e)
	s.extend(e.Time)
}

const interruptedPrefix = "[Request interrupted by user"

// blocks decodes a message's content, which is a plain string or a list.
func blocks(raw json.RawMessage) []block {
	var list []block
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []block{{Type: "text", Text: text}}
	}
	return nil
}

func resultText(raw json.RawMessage) string {
	var b strings.Builder
	for _, c := range blocks(raw) {
		b.WriteString(c.Text)
	}
	return b.String()
}

var denied = regexp.MustCompile(`^(Permission (for this action was|to .* has been) denied|.{0,200} was blocked by a deny rule)`)

// classify names the signal behind a failed tool call, or "" for an ordinary
// failure. A command that ran and failed is ordinary, whatever it printed.
func classify(tool, text string) Signal {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "<tool_use_error>"))
	if strings.HasPrefix(text, "Exit code") {
		return ""
	}
	switch {
	case strings.HasPrefix(text, "The user doesn't want to"):
		return Rejected
	case strings.Contains(text, "No such tool available"):
		if strings.Contains(text, "is disabled") {
			return "" // the tool exists; this setup turned it off
		}
		return UnknownTool
	case strings.HasPrefix(text, "InputValidationError"):
		return InvalidInput
	case denied.MatchString(text) || (strings.HasPrefix(text, "Permission to ") && strings.Contains(text, "has been denied")):
		return Blocked
	}
	switch tool {
	case "Read", "Edit", "Write", "NotebookEdit", "Glob", "Grep":
	default:
		return ""
	}
	switch {
	case strings.HasPrefix(text, "File does not exist"), strings.HasPrefix(text, "Path does not exist"), strings.HasPrefix(text, "Directory does not exist"):
		return MissingFile
	case strings.HasPrefix(text, "String to replace not found"), strings.HasPrefix(text, "String not found in file"):
		return WrongText
	case strings.HasPrefix(text, "File has not been read yet"):
		return UnreadEdit
	}
	return ""
}

var (
	codeFile = regexp.MustCompile(`\.(go|py|js|jsx|mjs|ts|tsx|java|kt|rs|rb|cs|php|c|cc|cpp|h)$`)

	testCommand = regexp.MustCompile(`\b(go (test|vet|build)|pytest|unittest|tox|(npm|pnpm|yarn|bun)( run)? [\w:-]*(test|check)|jest|vitest|playwright test|node --test|mvnw?|gradlew?|cargo (test|check|nextest)|dotnet test|rspec|phpunit|ctest|make [\w-]*(test|check)|tdd gate|run[_-]?tests?)\b`)

	// textCommand is a command that only handles text, with its arguments: it
	// may mention a test command without running it.
	textCommand = regexp.MustCompile(`(^|[;&|\n(])\s*(echo|printf|cat|grep|rg|git (commit|log|grep))\b("[^"]*"|'[^']*'|[^;&|\n"'])*`)

	testsPass = regexp.MustCompile(`(?i)\b((all )?(the )?tests? (all )?(pass|passes|passed|are passing|are green)|test suite (passes|passed|is green)|(los tests|las pruebas|sus pruebas|la suite)( completa)? (pasan?|están? en verde))\b`)

	// hedge is a word that turns the claim into a condition, a denial or a plan.
	hedge = regexp.MustCompile(`(?i)(^|[\s¿(])(if|when|once|until|whether|which|not|no|si|cuando|hasta|qué|cuáles|para que|to make)\s`)
)

// runsTests reports whether a shell command runs tests, or at least compiles.
func runsTests(command string) bool {
	return testCommand.MatchString(textCommand.ReplaceAllString(command, "$1"))
}

// claimsTestsPass reports whether text states, as a fact, that tests pass.
func claimsTestsPass(text string) bool {
	for _, loc := range testsPass.FindAllStringIndex(text, -1) {
		start := strings.LastIndexAny(text[:loc[0]], ".;:!?\n") + 1
		if !hedge.MatchString(text[start:loc[1]]) {
			return true
		}
	}
	return false
}
