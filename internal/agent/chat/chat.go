// Package chat is a conversation with a model beside the work: about the
// project as a whole, or about one task, with what that task has written in
// front of the model. Each conversation is its own, kept on disk where what
// it is about is kept, and goes on where it was left.
package chat

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// File is where a task's conversation is kept, in the task's folder; the
// project's is kept under the changes folder.
const File = "chat.jsonl"

// Message is one turn.
type Message struct {
	At    time.Time `json:"at"`
	Role  string    `json:"role"` // "person" or "model"
	Text  string    `json:"text"`
	Usage llm.Usage `json:"usage,omitzero"`
	Err   bool      `json:"err,omitempty"`
	// Sources are the pages a search of the web found that the answer
	// cites.
	Sources []llm.Citation `json:"sources,omitempty"`
	// Explains is the crossing of the task's record, a stop, that this
	// turn says the why of, unasked.
	Explains int `json:"explains,omitempty"`
	// Briefs is the question of the task's that this turn says, unasked,
	// what the person is to answer to: Question.Key.
	Briefs string `json:"briefs,omitempty"`
	// Ways are what the person can do now, offered with an explanation
	// or a brief, the one the model would take first.
	Ways []Way `json:"ways,omitempty"`
	// Form is how the turn was asked for, where it was written unasked:
	// one written before the form it is asked in now is written again.
	Form int `json:"form,omitempty"`
}

// spokenForm is the form a turn written unasked is asked in now: what
// happened found out and said plainly, with ways on of the case's own,
// each with what it is likely to cost.
const spokenForm = 8

// Outdated says whether m was written unasked in an earlier form than
// such turns are asked in now: it is not shown, and is written again.
func (m Message) Outdated() bool {
	return (m.Explains > 0 || m.Briefs != "") && m.Form < spokenForm
}

// Way is one way on offered to the person: what choosing it does, in
// their words, what it is likely to cost, and what is then done to the
// task — Act, one of Acts, with Words where the act takes them; Words ""
// where the person is to say them.
type Way struct {
	Label string `json:"label"`
	Act   string `json:"act"`
	Words string `json:"words,omitempty"`
	// Cost is what taking it is likely to cost, as the model estimates it
	// from what the work has cost so far — "about $0.30", "nothing" — ""
	// where it said none.
	Cost string `json:"cost,omitempty"`
}

// The acts a way can do, as the screens' commands of the same names: carry
// a stopped task on; carry it again from its plan or its specification,
// with words on what is to change; accept what it asks; send that back,
// with why; close it unfinished, with why.
const (
	ActResume = "resume"
	ActFix    = "fix"
	ActRespec = "respec"
	ActAccept = "accept"
	ActRefuse = "refuse"
	ActClose  = "close"
)

// Wordy says whether act takes words: what is to change, or why.
func Wordy(act string) bool {
	return act == ActFix || act == ActRespec || act == ActRefuse || act == ActClose
}

// plainly is how a turn the model writes unasked is to be written: as a
// person tells a colleague, with none of the method's inner words, the
// detail left to the screens' other panes.
const plainly = ` Write for a person who decides, not one who reads code, and did not watch the work: everyday words, as you would tell them face to face.` +
	` Never use the method's inner words — areas or their numbers, units, gates, the estate, admission, assurance, landing, agents' steps — nor test or function names, file paths, commands, error text or models; where a technical thing matters, say what it does for them instead.` +
	` Write what you say and the labels in the language the person has written in in this conversation, in English if they have not written; write words in English, as they are handed to the agents.`

// waysForm is how the model is asked to write a turn with ways on: its
// words, then a line of three dashes, then a way to a line.
const waysForm = "Write it as plain text, no markup: first what you say to the person; then a line holding only ---; then each way on its own line, as" +
	" act | label | cost | words — act one of the acts named, label what choosing it does and what it risks in a few plain words," +
	" cost what taking it is likely to cost as \"about $0.30\", or \"nothing\", words what the agents are told, empty where none."

// offering tells the model the acts it may offer the person in an answer:
// what they ask to have done is done here, by a way they take, not
// somewhere else.
func offering(acts []string) string {
	does := map[string]string{
		ActAccept: "confirms what the task asks, and it goes on",
		ActRefuse: "sends back what it asks about, to be written again as the words say",
		ActResume: "carries the stopped task on as it is",
		ActFix:    "carries it again from its plan, as the words say",
		ActRespec: "carries it again from its specification, as the words say",
		ActClose:  "closes it unfinished, the words saying why",
	}
	var b strings.Builder
	b.WriteString("You do nothing yourself, but the person can have these done from this conversation:\n\n")
	for _, a := range acts {
		b.WriteString("- " + a + ": " + does[a] + "\n")
	}
	b.WriteString("\nWhere they ask for something to be done, or how to go on, never tell them to submit it elsewhere and never offer the words of an intent for it: answer in a sentence or two, and offer the ways that do it. " +
		waysForm + " Where they only ask a question, answer it, with no line of dashes and no ways." + asStands + plainly)
	return b.String()
}

// spoken is the model's answer read as what it says and the ways it
// offers, those whose act is one of acts; ok false where it says nothing.
// An answer without the line of dashes is all said, with no ways.
func spoken(answer string, acts ...string) (said string, ways []Way, ok bool) {
	lines := strings.Split(strings.TrimSpace(answer), "\n")
	cut := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) == "---" {
			cut = i
			break
		}
	}
	said = strings.TrimSpace(strings.Join(lines[:cut], "\n"))
	for _, l := range lines[min(cut+1, len(lines)):] {
		parts := strings.SplitN(strings.TrimLeft(strings.TrimSpace(l), "-*0123456789. "), "|", 4)
		if len(parts) < 2 {
			continue
		}
		w := Way{Act: strings.ToLower(strings.TrimSpace(parts[0])), Label: strings.TrimSpace(parts[1])}
		switch len(parts) {
		case 3: // written without its cost
			w.Words = strings.TrimSpace(parts[2])
		case 4:
			w.Cost, w.Words = strings.TrimSpace(parts[2]), strings.TrimSpace(parts[3])
		}
		if w.Label != "" && slices.Contains(acts, w.Act) {
			ways = append(ways, w)
		}
	}
	return said, ways, said != ""
}

// Thread is one conversation. Its methods may be called from any goroutine.
type Thread struct {
	// Path is the file the conversation is kept in.
	Path string
	// About gathers what the model is handed about the subject, read anew
	// for each question so that it is never stale.
	About func() string
	// Ground, where given, is what the model may read while it answers —
	// files, folders, a search — and never change; looked for anew for each
	// answer, as a change's worktree comes and goes.
	Ground func() Ground
	// Acts, where given, is what the person may have done to the subject as
	// it stands now: the ways an answer to them may offer, for them to take.
	Acts func() []string
	// Bounds, where given, are how much of the conversation is sent again
	// and how far the model may read, asked anew for each question; their
	// defaults where nil or zero.
	Bounds func() tuning.Set

	mu      sync.Mutex
	msgs    []Message
	waiting bool
	partial strings.Builder // the answer so far, while it is written
	size    int64           // how much of the file the conversation holds
}

// Partial is the answer being written now, as far as it has come.
func (t *Thread) Partial() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	said, _, _ := strings.Cut(t.partial.String(), "\n---") // the ways are shown once they are whole
	return said
}

// streamer is a model that hands over its answer as it writes it.
type streamer interface {
	Stream(ctx context.Context, msgs []llm.Message, tools []llm.Tool, said func(string)) (llm.Message, llm.Usage, error)
}

// Open reads the conversation kept at path, or starts one.
func Open(path string, about func() string) *Thread {
	t := &Thread{Path: path, About: about}
	t.msgs, t.size = readTurns(path)
	return t
}

// Reread takes in what another writer — the service, saying why a task
// could not go on — added to the file since it was read.
func (t *Thread) Reread() {
	fi, err := os.Stat(t.Path)
	if err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.waiting || fi.Size() == t.size {
		return
	}
	t.msgs, t.size = readTurns(t.Path)
}

// readTurns is the turns kept at path, and how much of the file they are.
func readTurns(path string) ([]Message, int64) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0
	}
	defer f.Close()
	var msgs []Message
	var size int64
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		size += int64(len(sc.Bytes())) + 1
		var m Message
		if json.Unmarshal(sc.Bytes(), &m) == nil {
			msgs = append(msgs, m)
		}
	}
	return msgs, size
}

// Messages is the conversation so far.
func (t *Thread) Messages() []Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.msgs)
}

// Waiting reports whether a question is out.
func (t *Thread) Waiting() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.waiting
}

// Cost is what the conversation has spent.
func (t *Thread) Cost() float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	var c float64
	for _, m := range t.msgs {
		c += m.Usage.CostUSD
	}
	return c
}

// ErrBusy is asking while the last question is still out.
var ErrBusy = errors.New("chat: the last question has not been answered")

const system = `You are talking with the person who runs this project through iFlow, a method that carries software changes from intent to landing with one-shot agents. Answer plainly and briefly, in the language the person writes in. You are handed what the project or task says about itself; ground your answers in it and say when it does not say. You cannot change files or run anything; when what the person wants is a change, say so and offer the words of an intent for it.`

// Ask puts the person's text to the model and keeps both, calling changed
// whenever the thread changes: a piece of the answer as it is written, and
// the answer once it has come. It returns at once; the model is asked in
// its own goroutine.
func (t *Thread) Ask(ctx context.Context, m llm.Model, text string, changed func()) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	t.mu.Lock()
	if t.waiting {
		t.mu.Unlock()
		return ErrBusy
	}
	t.waiting = true
	q := Message{At: time.Now(), Role: "person", Text: text}
	t.msgs = append(t.msgs, q)
	history := slices.Clone(t.msgs)
	t.mu.Unlock()
	t.keep(q)
	go func() {
		about := ""
		if t.About != nil {
			about = t.About()
		}
		var acts []string
		if t.Acts != nil {
			acts = t.Acts()
		}
		if len(acts) > 0 {
			about += "\n\n# What can be done now\n\n" + offering(acts)
		}
		said := func(piece string) {
			t.mu.Lock()
			t.partial.WriteString(piece)
			t.mu.Unlock()
			if changed != nil {
				changed() // a new frame shows the piece
			}
		}
		answer, sources, u, err := ask(ctx, m, t.bounds(), about, t.ground(), history, said)
		a := Message{At: time.Now(), Role: "model", Text: strings.TrimSpace(answer), Usage: u, Sources: sources}
		if text, ways, ok := spoken(answer, acts...); ok && len(ways) > 0 {
			a.Text, a.Ways = text, ways
		}
		if err != nil {
			a.Text, a.Err = err.Error(), true
		}
		t.mu.Lock()
		t.msgs = append(t.msgs, a)
		t.waiting = false
		t.partial.Reset()
		t.mu.Unlock()
		t.keep(a)
		if changed != nil {
			changed()
		}
	}()
	return nil
}

// searcher is a model whose server can search the web for it.
type searcher interface{ Searches() bool }

// searches says whether m may search the web while it answers.
func searches(m llm.Model) bool {
	s, ok := m.(searcher)
	return ok && s.Searches()
}

// ask hands the model the subject and the conversation: as turns, to a
// model that holds a conversation, and as one prompt to one that does not.
// A model whose server searches the web may search it, and what it cites is
// answered beside its words.
func ask(ctx context.Context, m llm.Model, bounds tuning.Set, about string, ground Ground, history []Message, said func(string)) (string, []llm.Citation, llm.Usage, error) {
	sys := system
	var web []llm.Tool
	if searches(m) {
		sys += " You have a tool that searches the web, and you use it when the question asks for what the project's own documents cannot say — a library's current version, how something is done now; say which pages you rely on." +
			" An earlier answer in this conversation may say you cannot search the web: that is no longer so."
		web = []llm.Tool{llm.WebSearch()}
	}
	if about != "" {
		sys += "\n\n# What you are handed\n\n" + about
	}
	if ground.Note != "" {
		sys += "\n\n# What you may read\n\n" + ground.Note
	}
	history = recent(history, bounds.Chat.HistoryRunes)
	if c, ok := m.(harness.Chatter); ok {
		msgs := []llm.Message{{Role: "system", Content: sys}}
		for _, h := range history {
			if h.Err {
				continue
			}
			role := "user"
			if h.Role == "model" {
				role = "assistant"
			}
			msgs = append(msgs, llm.Message{Role: role, Content: h.Text})
		}
		turn := func(msgs []llm.Message, tools []llm.Tool) (llm.Message, llm.Usage, error) {
			if s, ok := m.(streamer); ok {
				return s.Stream(ctx, msgs, tools, said)
			}
			return c.Chat(ctx, msgs, tools)
		}
		if ground.Dir == "" {
			r, u, err := turn(msgs, web)
			return r.Content, llm.Sources(r.Annotations), u, err
		}
		return look(turn, harness.NewReader(ctx, bounds.Agent, ground.Dir, ground.Beside...), msgs, web, bounds.Chat.LookRounds)
	}
	var b strings.Builder
	for _, h := range history[:len(history)-1] {
		if !h.Err {
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", h.Role, h.Text)
		}
	}
	prompt := history[len(history)-1].Text
	if b.Len() > 0 {
		prompt = "# The conversation so far\n\n" + b.String() + "# The person now\n\n" + prompt
	}
	answer, u, err := m.Ask(ctx, sys, prompt)
	return answer, nil, u, err
}

// look lets the model read the repository before it answers: each turn
// that calls a tool is answered and the model asked again, until it
// answers in words or has read in rounds turns, as much as it may.
func look(turn func([]llm.Message, []llm.Tool) (llm.Message, llm.Usage, error), r harness.Reader, msgs []llm.Message, web []llm.Tool, rounds int) (string, []llm.Citation, llm.Usage, error) {
	msgs[0].Content += "\n\nYou may read the repository with the tools you are given — a file, a folder, a search — before you answer; read what the question needs and no more."
	var total llm.Usage
	var cited []llm.Annotation
	tools := append(r.Tools(), web...)
	for round := 0; ; round++ {
		if round == rounds {
			tools = nil // enough reading: answer with what has been read
		}
		reply, u, err := turn(msgs, tools)
		total = total.Add(u)
		cited = append(cited, reply.Annotations...)
		if err != nil || len(reply.ToolCalls) == 0 {
			return reply.Content, llm.Sources(cited), total, err
		}
		if tools == nil { // it would read on, and may read no more
			if reply.Content == "" {
				return "", llm.Sources(cited), total, errors.New("the model read as much as it may and gave no answer")
			}
			return reply.Content, llm.Sources(cited), total, nil
		}
		reply.Role, reply.Annotations = "assistant", nil // what the server attached is not sent back to it
		msgs = append(msgs, reply)
		for _, call := range reply.ToolCalls {
			msgs = append(msgs, llm.Message{Role: "tool", ToolCallID: call.ID, Name: call.Function.Name, Content: r.Call(call)})
		}
	}
}

// asStands is what keeps advice on what is true now: a document is
// written again after what was said of it, and what stood in the way once
// may be gone.
const asStands = " The documents above and the project are as they stand now. The record, and what was said or asked for before, tell of earlier versions:" +
	" what they call wrong may be settled since, so call a thing wrong only where you find it in the documents, the checks or the code as they are now, and never repeat it from them." +
	" A review's findings that did not stop the work are advice, not something left to settle." +
	" That nothing else the project had is broken — every test it had still passes — is asked of every change by the method itself, in the same words," +
	" and is judged in a full copy of the project with its history: it is not the author's to reword, sending the change back leaves it as it is, and no way you offer asks for that." +
	" Where the person sent something back already and it stands as it stood, say that sending it back again would change nothing."

// conversed is the conversation without what was said unasked of earlier
// stops and questions: each was true of what stood then, and a model
// handed it repeats it of what stands now.
func conversed(h []Message) []Message {
	return slices.DeleteFunc(slices.Clone(h), func(m Message) bool { return m.Explains != 0 || m.Briefs != "" })
}

// recent is the latest turns that fit within runes, the last always; the
// oldest go first.
func recent(h []Message, runes int) []Message {
	n := 0
	for i := len(h) - 1; i >= 0; i-- {
		n += len([]rune(h[i].Text))
		if n > runes && i < len(h)-1 {
			return h[i+1:]
		}
	}
	return h
}

// Ground is where a conversation's model reads: Dir is the repository its
// paths are relative to, "" for none; Beside is the folders it may read
// besides, each by its absolute path; and Note, where the two need telling
// apart, says what each is.
type Ground struct {
	Dir    string
	Beside []string
	Note   string
}

// ground is what the model may read now.
func (t *Thread) ground() Ground {
	if t.Ground == nil {
		return Ground{}
	}
	return t.Ground()
}

// bounds is what the thread is held to now, every field set.
func (t *Thread) bounds() tuning.Set {
	if t.Bounds == nil {
		return tuning.Set{}.Filled()
	}
	return t.Bounds().Filled()
}

func (t *Thread) keep(m Message) {
	if t.Path == "" {
		return
	}
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(t.Path), 0o755)
	f, err := os.OpenFile(t.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err == nil {
		t.mu.Lock()
		t.size += int64(len(b)) + 1
		t.mu.Unlock()
	}
}

// Stop is how a task's record ends when the task could not go on: the
// crossing, and why it stopped.
type Stop struct {
	N   int
	Why string
	// Made is what the task made so far, its change as a diff, where it
	// made any; Spent, what it spent, in dollars, and Spending, what each
	// part of the work spent, a line each; Checks, what the checks it
	// stopped on said, where it stopped on checks.
	Made     string
	Spent    float64
	Spending string
	Checks   string
}

// StopOf is the stop the record of the task in dir ends on, when it could
// not go on — not when a person stopped it, who knows why.
func StopOf(dir string) (Stop, bool) {
	rec, err := artifact.ReadRecord(dir)
	if err != nil || len(rec) == 0 {
		return Stop{}, false
	}
	last := rec[len(rec)-1]
	if last.Stage != "stopped" || strings.HasPrefix(last.Note, "stopped by ") {
		return Stop{}, false
	}
	return Stop{N: last.N, Why: last.Note}, true
}

// Explained says whether the conversation says the why of the stop n.
func (t *Thread) Explained(n int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.ContainsFunc(t.msgs, func(m Message) bool { return m.Explains == n && m.Form >= spokenForm })
}

// Explain writes into the conversation, unasked, why the task could not go
// on and what is now the person's to decide, once for each stop. It returns
// once the turn is kept.
func (t *Thread) Explain(ctx context.Context, m llm.Model, stop Stop) error {
	t.mu.Lock()
	if t.waiting {
		t.mu.Unlock()
		return ErrBusy
	}
	if slices.ContainsFunc(t.msgs, func(m Message) bool { return m.Explains == stop.N && m.Form >= spokenForm }) {
		t.mu.Unlock()
		return nil
	}
	t.waiting = true
	history := slices.Clone(t.msgs)
	t.mu.Unlock()
	about := ""
	if t.About != nil {
		about = t.About()
	}
	made := "nothing yet"
	if strings.TrimSpace(stop.Made) != "" {
		made = "\n\n" + stop.Made
	}
	checks := ""
	if strings.TrimSpace(stop.Checks) != "" {
		checks = "\n\nWhat the checks it stopped on said:\n\n" + stop.Checks
	}
	spending := ""
	if strings.TrimSpace(stop.Spending) != "" {
		spending = ", by part of the work:\n" + stop.Spending
	}
	brief := Message{Role: "person", Text: "The task has stopped and cannot go on by itself. Its record says:\n\n" + stop.Why +
		fmt.Sprintf("\n\nIt has spent $%.2f so far%s\n\nWhat it has made, its change as a diff: %s", stop.Spent, spending, made) + checks +
		"\n\nFirst find out what really happened: read the change and what the checks said above, and what you need of the project and of the task's documents, until you know the cause, not only the symptom." + asStands +
		" Then answer. " + waysForm +
		" What you say is three short parts, each on its own line and begun with its name:" +
		" \"Problem:\" one or two sentences on what is wrong, said as what it means for the person — as \"The change is written, but nothing has checked that it works.\";" +
		" \"Cause:\" one or two sentences on why it happened;" +
		" \"My advice:\" the way you would take and why, in one or two sentences, ending with a question asking which way they choose." +
		" The ways: two to four real alternatives, the advised first, each leading somewhere different — never two that differ only in wording." +
		" Each label says what happens if it is chosen and what it risks; its cost is estimated from what the parts of the work it carries again have cost so far." +
		" Act " + ActResume + " carries it on as it is — offer it only where that could succeed;" +
		" act " + ActFix + " carries it again from its plan and act " + ActRespec + " from its specification, each with words telling the agents exactly what is to change and why;" +
		" act " + ActClose + " closes it unfinished, with words saying why for its record — offer it where finishing is not worth it." +
		plainly}
	b := t.bounds()
	answer, _, u, err := ask(ctx, m, b, about, t.ground(), append(recent(conversed(history), b.Chat.HistoryRunes), brief), nil)
	a := Message{At: time.Now(), Role: "model", Usage: u, Explains: stop.N, Form: spokenForm}
	if err == nil {
		said, ways, ok := spoken(answer, ActResume, ActFix, ActRespec, ActClose)
		a.Text, a.Ways = said, ways
		if !ok {
			err = errors.New("the model did not answer as asked")
		}
	}
	if err != nil {
		a.Text, a.Err, a.Ways = "It stopped, and I could not work out why. Ask me about it, and I will look again; what the checks said is in the Progress pane.", true, nil
	}
	t.mu.Lock()
	t.msgs = append(t.msgs, a)
	t.waiting = false
	t.mu.Unlock()
	t.keep(a)
	return nil
}

// Question is what a task waits for the person to answer. Key tells one
// asking from the next: the same words asked again of a specification
// written again are another question.
type Question struct {
	Key, Text string
	// Spent is what the task has spent so far, in dollars, and Spending
	// what each part of the work spent, a line each: what the ways' costs
	// are estimated from.
	Spent    float64
	Spending string
}

// Briefed says whether the conversation said already what the question
// keyed key asks of the person.
func (t *Thread) Briefed(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.ContainsFunc(t.msgs, func(m Message) bool { return m.Briefs == key && m.Form >= spokenForm })
}

// Brief writes into the conversation, unasked, what the person is to
// answer to the question the task waits on: what the change does, and
// exactly what they confirm — where to look, what should be true — in a
// few lines, once for each question. Where the model cannot say it, the
// question is written as the task asks it. It returns once the turn is
// kept.
func (t *Thread) Brief(ctx context.Context, m llm.Model, q Question) error {
	t.mu.Lock()
	if t.waiting {
		t.mu.Unlock()
		return ErrBusy
	}
	if slices.ContainsFunc(t.msgs, func(m Message) bool { return m.Briefs == q.Key && m.Form >= spokenForm }) {
		t.mu.Unlock()
		return nil
	}
	t.waiting = true
	history := slices.Clone(t.msgs)
	t.mu.Unlock()
	about := ""
	if t.About != nil {
		about = t.About()
	}
	spending := ""
	if strings.TrimSpace(q.Spending) != "" {
		spending = ", by part of the work:\n" + q.Spending
	}
	brief := Message{Role: "person", Text: "The task waits for the person's answer. It asks them:\n\n" + q.Text +
		fmt.Sprintf("\n\nIt has spent $%.2f so far%s", q.Spent, spending) +
		"\n\nFirst read what you need of the task's documents and of the project to know what the person is really deciding." + asStands +
		" Then answer. " + waysForm +
		" What you say is three short parts, each on its own line and begun with its name:" +
		" \"Question:\" what they are asked to decide and what it means if they agree, in one or two sentences;" +
		" \"What I found:\" whatever in the documents or the code should make them doubt it, or that you found nothing, in one or two sentences;" +
		" \"My advice:\" what you would answer and why, ending with the question to them." +
		" The ways: act " + ActAccept + " confirms it; act " + ActRefuse + " sends it back, with words telling the agents what is wrong and why — each concrete reason you found its own way, and one with empty words where only the person can say why." +
		" Each label says what happens if it is chosen; its cost is what the work it lets go on is likely to cost, estimated from what the parts of the work have cost so far — a way that lets the building go on is never free." + plainly}
	b := t.bounds()
	answer, _, u, err := ask(ctx, m, b, about, t.ground(), append(recent(conversed(history), b.Chat.HistoryRunes), brief), nil)
	a := Message{At: time.Now(), Role: "model", Usage: u, Briefs: q.Key, Form: spokenForm}
	if err == nil {
		said, ways, ok := spoken(answer, ActAccept, ActRefuse)
		a.Text, a.Ways = said, ways
		if !ok {
			err = errors.New("the model did not answer as asked")
		}
	}
	if err != nil {
		a.Text, a.Err = "It waits for your answer: "+q.Text, true
		a.Ways = []Way{{Label: "Yes, confirm it", Act: ActAccept}, {Label: "No — you say why", Act: ActRefuse}}
	}
	t.mu.Lock()
	t.msgs = append(t.msgs, a)
	t.waiting = false
	t.mu.Unlock()
	t.keep(a)
	return nil
}
