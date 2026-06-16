// Package issues holds FlowBoard's domain layer: the issue store plus the
// commands, query, events, and subscribers that every surface (web forms,
// MCP tools, automations) routes through. Nothing here knows about HTTP — the
// generated web adapters and the future MCP server both call these contracts
// via runtime/contracts ExecuteCommandForRole, so business logic lives once.
package issues

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cssbruno/gowdk/runtime/contracts"
	"github.com/cssbruno/gowdk/runtime/response"
)

// --- Domain model -----------------------------------------------------------

// Column order is the board's left-to-right workflow.
var columnOrder = []string{"backlog", "todo", "in_progress", "review", "done"}

var columnTitles = map[string]string{
	"backlog":     "Backlog",
	"todo":        "Todo",
	"in_progress": "In Progress",
	"review":      "Review",
	"done":        "Done",
}

func validStatus(s string) bool {
	_, ok := columnTitles[s]
	return ok
}

// Issue is one card on the board.
type Issue struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
	Assignee string `json:"assignee"`
	Created  string `json:"created"`
}

// --- Store ------------------------------------------------------------------

// store is the in-memory state for the vertical slice. Phase 1 of the roadmap
// swaps this for SQLite behind the same accessor methods; the commands below
// never change.
type memStore struct {
	mu     sync.RWMutex
	seq    int
	byID   map[string]*Issue
	order  []string // insertion order for stable rendering
	audit  []string
}

var store = &memStore{byID: map[string]*Issue{}}

func (s *memStore) create(title, status string) *Issue {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	issue := &Issue{
		ID:       fmt.Sprintf("FB-%d", s.seq),
		Title:    title,
		Status:   status,
		Priority: "medium",
		Created:  time.Now().UTC().Format(time.RFC3339),
	}
	s.byID[issue.ID] = issue
	s.order = append(s.order, issue.ID)
	return issue
}

func (s *memStore) move(id, to string) (from string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	issue, exists := s.byID[id]
	if !exists {
		return "", false
	}
	from = issue.Status
	issue.Status = to
	return from, true
}

func (s *memStore) snapshot() []Issue {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Issue, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, *s.byID[id])
	}
	return out
}

func (s *memStore) recordAudit(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, line)
}

// AuditLog returns a copy of the audit trail, newest last. Used by the activity
// surface and (later) the MCP get_activity tool.
func AuditLog() []string {
	store.mu.RLock()
	defer store.mu.RUnlock()
	return append([]string(nil), store.audit...)
}

// --- Contract types ---------------------------------------------------------

// GetBoard is the read model behind the board page and the MCP list-issues tool.
type GetBoard struct{}

// BoardData is the JSON shape returned by the g:query adapter.
type BoardData struct {
	Columns  []BoardColumn `json:"columns"`
	Count    int           `json:"count"`
	Activity []string      `json:"activity"`
}

type BoardColumn struct {
	Status string  `json:"status"`
	Title  string  `json:"title"`
	Issues []Issue `json:"issues"`
}

// CreateIssue is backend intent: add a card. Issued by the web form today and
// the MCP create_issue tool later — same handler, same validation.
type CreateIssue struct {
	Title  string
	Status string
}

type CreateIssueResult struct {
	ID string `json:"id"`
}

// MoveIssue moves a card between columns.
type MoveIssue struct {
	IssueID  string
	ToStatus string
}

type MoveIssueResult struct {
	OK bool `json:"ok"`
}

// Domain events — backend facts emitted after a command succeeds.
type IssueCreated struct {
	ID     string
	Title  string
	Status string
}

type IssueMoved struct {
	ID   string
	From string
	To   string
}

// --- Registration ------------------------------------------------------------

// Register wires every contract into the runtime registry. The generated web
// app discovers this function by scanning; a worker binary or the MCP server
// call the same registrations, so all surfaces share one source of truth.
func Register(r *contracts.Registry) {
	// Registered for both web (generated form adapters) and api (the MCP server).
	// One handler, two surfaces — role filtering is the only difference.
	contracts.RegisterQuery[GetBoard, BoardData](r, LoadBoard, contracts.RoleWeb, contracts.RoleAPI)
	contracts.RegisterCommand[CreateIssue, CreateIssueResult](r, HandleCreateIssue, contracts.RoleWeb, contracts.RoleAPI)
	contracts.RegisterCommand[MoveIssue, MoveIssueResult](r, HandleMoveIssue, contracts.RoleWeb, contracts.RoleAPI)

	// Audit records every state change once. Registered with no explicit role so
	// it runs in-process for this single-binary slice. Production moves it to
	// RoleWorker behind an outbox + event worker (runtime/contracts/fileoutbox).
	contracts.RegisterDomainEvent[IssueCreated](r, AuditIssueCreated)
	contracts.RegisterDomainEvent[IssueMoved](r, AuditIssueMoved)

	// Either domain event refreshes the board region live over SSE.
	contracts.RegisterInvalidation[IssueCreated, GetBoard](r)
	contracts.RegisterInvalidation[IssueMoved, GetBoard](r)
}

// --- Local registry for non-web surfaces ------------------------------------

// localRegistry lets non-web callers (server actions today, automations and the
// MCP server later) run the exact same commands as the generated web adapters,
// with in-process subscriber dispatch so audit/events fire. The generated web
// app builds its own registry from Register; both share the package-level store.
var localRegistry = contracts.NewRegistry()

func init() { Register(localRegistry) }

// RunCreateIssue executes CreateIssue through FlowBoard's registry.
func RunCreateIssue(ctx context.Context, cmd CreateIssue) (CreateIssueResult, error) {
	return contracts.ExecuteCommand[CreateIssue, CreateIssueResult](ctx, localRegistry, cmd)
}

// RunMoveIssue executes MoveIssue through FlowBoard's registry.
func RunMoveIssue(ctx context.Context, cmd MoveIssue) (MoveIssueResult, error) {
	return contracts.ExecuteCommand[MoveIssue, MoveIssueResult](ctx, localRegistry, cmd)
}

// --- API role surface (MCP) --------------------------------------------------
// These run the SAME handlers as the web adapters, but under RoleAPI, so an MCP
// client only reaches contracts granted the api role. A contract not registered
// for api returns role_not_allowed instead of executing.

func APICreateIssue(ctx context.Context, cmd CreateIssue) (CreateIssueResult, error) {
	return contracts.ExecuteCommandForRole[CreateIssue, CreateIssueResult](ctx, localRegistry, contracts.RoleAPI, cmd)
}

func APIMoveIssue(ctx context.Context, cmd MoveIssue) (MoveIssueResult, error) {
	return contracts.ExecuteCommandForRole[MoveIssue, MoveIssueResult](ctx, localRegistry, contracts.RoleAPI, cmd)
}

func APIBoard(ctx context.Context) (BoardData, error) {
	return contracts.ExecuteQueryForRole[GetBoard, BoardData](ctx, localRegistry, contracts.RoleAPI, GetBoard{})
}

// --- Handlers ----------------------------------------------------------------

// LoadBoard is the query handler (read-only).
func LoadBoard(_ context.Context, _ GetBoard) (BoardData, error) {
	return Board(), nil
}

// Board builds the structured read model from the store. Shared by the query
// handler (JSON for MCP/clients) and the page load function (HTML rendering).
func Board() BoardData {
	issuesByStatus := map[string][]Issue{}
	for _, issue := range store.snapshot() {
		issuesByStatus[issue.Status] = append(issuesByStatus[issue.Status], issue)
	}
	data := BoardData{}
	for _, status := range columnOrder {
		col := BoardColumn{Status: status, Title: columnTitles[status], Issues: issuesByStatus[status]}
		sort.SliceStable(col.Issues, func(i, j int) bool { return col.Issues[i].ID < col.Issues[j].ID })
		data.Columns = append(data.Columns, col)
		data.Count += len(col.Issues)
	}
	data.Activity = AuditLog()
	return data
}

func HandleCreateIssue(ctx context.Context, cmd CreateIssue) (CreateIssueResult, error) {
	title := strings.TrimSpace(cmd.Title)
	if title == "" {
		return CreateIssueResult{}, response.NewHandlerError(400, "title is required", nil)
	}
	status := cmd.Status
	if !validStatus(status) {
		status = "todo"
	}
	issue := store.create(title, status)
	if err := contracts.EmitDomain(ctx, IssueCreated{ID: issue.ID, Title: title, Status: status}); err != nil {
		return CreateIssueResult{}, err
	}
	return CreateIssueResult{ID: issue.ID}, nil
}

func HandleMoveIssue(ctx context.Context, cmd MoveIssue) (MoveIssueResult, error) {
	id := strings.TrimSpace(cmd.IssueID)
	if !validStatus(cmd.ToStatus) {
		return MoveIssueResult{}, response.NewHandlerError(400, "unknown target status", nil)
	}
	from, ok := store.move(id, cmd.ToStatus)
	if !ok {
		return MoveIssueResult{}, response.NewHandlerError(404, "issue not found", nil)
	}
	if from == cmd.ToStatus {
		return MoveIssueResult{OK: true}, nil
	}
	if err := contracts.EmitDomain(ctx, IssueMoved{ID: id, From: from, To: cmd.ToStatus}); err != nil {
		return MoveIssueResult{}, err
	}
	return MoveIssueResult{OK: true}, nil
}

// --- Subscribers -------------------------------------------------------------

func AuditIssueCreated(_ context.Context, e IssueCreated) error {
	store.recordAudit(fmt.Sprintf("created %s %q in %s", e.ID, e.Title, columnTitles[e.Status]))
	return nil
}

func AuditIssueMoved(_ context.Context, e IssueMoved) error {
	store.recordAudit(fmt.Sprintf("moved %s from %s to %s", e.ID, columnTitles[e.From], columnTitles[e.To]))
	return nil
}

