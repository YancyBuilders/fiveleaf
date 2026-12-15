package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	sdk "github.com/coder/acp-go-sdk"
)

func (c *Client) handle(ctx context.Context, method string, raw json.RawMessage) (any, *sdk.RequestError) {
	var result any
	var err error
	switch method {
	case "session/update":
		var tagged struct {
			SessionID string `json:"sessionId"`
			Update    struct {
				Type string `json:"sessionUpdate"`
			} `json:"update"`
		}
		var legacy struct {
			SessionID string `json:"sessionId"`
			Update    struct {
				Type           string `json:"sessionUpdate"`
				CurrentModelID string `json:"currentModelId"`
			} `json:"update"`
		}
		if json.Unmarshal(raw, &tagged) == nil && tagged.Update.Type == "subagent_update" {
			err = c.subagent(tagged.SessionID, raw)
			if err == nil {
				break
			}
		}
		if json.Unmarshal(raw, &tagged) == nil && tagged.Update.Type == "session_message" {
			err = c.sessionMessage(tagged.SessionID, raw)
			if err == nil {
				break
			}
		}
		if json.Unmarshal(raw, &legacy) == nil && legacy.Update.Type == "current_model_update" {
			err = c.updateLegacyModel(legacyModelUpdate{legacy.SessionID, legacy.Update.CurrentModelID})
			break
		}
		var p Update
		if err = json.Unmarshal(raw, &p); err == nil {
			err = c.update(p)
		}
	case "session/request_permission":
		var p PermissionRequest
		if err = json.Unmarshal(raw, &p); err == nil {
			result, err = c.permission(ctx, p)
		}
	case "fs/read_text_file":
		var p ReadRequest
		if err = json.Unmarshal(raw, &p); err == nil {
			result, err = c.read(ctx, p)
		}
	case "fs/write_text_file":
		// The SDK's generated validator rejects an empty string, although ACP
		// permits empty files. Check field presence instead of string length.
		var fields struct {
			Content *string `json:"content"`
		}
		var p WriteRequest
		if err = json.Unmarshal(raw, &p); err == nil {
			err = json.Unmarshal(raw, &fields)
			if err == nil && fields.Content == nil {
				err = errors.New("content is required")
			}
			if err == nil {
				result, err = c.write(ctx, p)
			}
		}
	default:
		return nil, sdk.NewMethodNotFound(method)
	}
	if err == nil {
		return result, nil
	}
	var requestError *sdk.RequestError
	if errors.As(err, &requestError) {
		return nil, requestError
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, sdk.NewRequestCancelled(nil)
	}
	return nil, sdk.NewInvalidParams(map[string]any{"error": err.Error()})
}

func (c *Client) update(p Update) error {
	c.updateMu.Lock()
	defer c.updateMu.Unlock()
	if c.ctx.Err() != nil {
		return nil
	}
	sessionID := string(p.SessionId)
	c.mu.Lock()
	_, known := c.sessions[sessionID]
	parent := c.parentSessionLocked(sessionID)
	c.mu.Unlock()
	if !known {
		if parent != "" {
			if p.Meta == nil {
				p.Meta = map[string]any{}
			}
			p.Meta["fiveleaf_subagent"] = sessionID
			if p.Update.ToolCall != nil || p.Update.ToolCallUpdate != nil {
				if updateMeta := p.Update.ToolCall; updateMeta != nil {
					if updateMeta.Meta == nil {
						updateMeta.Meta = map[string]any{}
					}
					updateMeta.Meta["fiveleaf_subagent"] = sessionID
				}
				if updateMeta := p.Update.ToolCallUpdate; updateMeta != nil {
					if updateMeta.Meta == nil {
						updateMeta.Meta = map[string]any{}
					}
					updateMeta.Meta["fiveleaf_subagent"] = sessionID
				}
			}
			p.SessionId = sdk.SessionId(parent)
			c.handler.Update(p)
			return nil
		}
		if c.loading != "" && c.loading == sessionID && p.Update.ConfigOptionUpdate == nil && p.Update.CurrentModeUpdate == nil && p.Update.UsageUpdate == nil && p.Update.AvailableCommandsUpdate == nil {
			if c.replay != nil {
				c.replay.record(p.Update)
			}
			return nil
		}
		if c.creating && len(c.early) < 64 {
			c.early = append(c.early, earlySessionUpdate{update: p})
			return nil
		}
		if c.creating {
			return ErrUnknownSession
		}
		if strings.Contains(sessionID, ":subagent:") && len(c.pendingChildren) < 32 && len(c.pendingChildren[sessionID]) < 128 {
			c.pendingChildren[sessionID] = append(c.pendingChildren[sessionID], p)
			return nil
		}
		return ErrUnknownSession
	}
	if c.cacheSessionUpdate(p) {
		c.handler.Update(p)
	}
	return nil
}

// parentSessionLocked finds the top-level session whose announcement names
// sessionID. c.mu must be held.
// Codex sends a child's updates over the parent's connection; the child keeps
// its own payload, while the UI applies it to the conversation that owns it.
func (c *Client) parentSessionLocked(sessionID string) string {
	for parent, state := range c.sessions {
		if state.children[sessionID] != nil {
			return parent
		}
	}
	return ""
}

type subagentUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	SessionID     string `json:"sessionId"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	State         struct {
		State string `json:"state"`
	} `json:"state"`
}

func (c *Client) subagent(parent string, raw json.RawMessage) error {
	var envelope struct {
		Update subagentUpdate `json:"update"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	p := envelope.Update
	if parent == "" || p.SessionID == "" || p.SessionID == parent {
		return nil
	}
	directParent := parent
	c.mu.Lock()
	if root := c.parentSessionLocked(parent); root != "" {
		parent = root
	}
	if owner := c.parentSessionLocked(p.SessionID); c.sessions[p.SessionID] != nil || owner != "" && owner != parent {
		c.mu.Unlock()
		return nil
	}
	state := c.sessions[parent]
	if state != nil {
		if state.children == nil {
			state.children = make(map[string]*sessionState)
		}
		child := state.children[p.SessionID]
		if child == nil {
			child = &sessionState{context: subagentContextPrefix + p.SessionID}
			state.children[p.SessionID] = child
		}
	}
	if state == nil {
		c.mu.Unlock()
		return nil
	}
	pendingChild := c.pendingChildren[p.SessionID]
	delete(c.pendingChildren, p.SessionID)
	c.mu.Unlock()
	var update Update
	update.SessionId = sdk.SessionId(parent)
	var decoded struct {
		Update map[string]any `json:"update"`
	}
	if json.Unmarshal(raw, &decoded) == nil && decoded.Update != nil {
		if decoded.Update["sessionId"] == parent {
			decoded.Update["sessionId"] = p.SessionID
		}
		update.Meta = map[string]any{"update": decoded.Update}
	} else {
		update.Meta = map[string]any{"update": raw}
	}
	if directParent != parent {
		update.Meta["fiveleaf_subagent_parent"] = directParent
	}
	c.handler.Update(update)
	for _, childUpdate := range pendingChild {
		if childUpdate.Meta == nil {
			childUpdate.Meta = map[string]any{}
		}
		childUpdate.Meta["fiveleaf_subagent"] = p.SessionID
		childUpdate.SessionId = sdk.SessionId(parent)
		c.handler.Update(childUpdate)
	}
	return nil
}

func (c *Client) childSession(sessionID string) (string, *sessionState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for parent, state := range c.sessions {
		if child := state.children[sessionID]; child != nil {
			return parent, child
		}
	}
	return "", nil
}

func (c *Client) sessionMessage(session string, raw json.RawMessage) error {
	var p struct {
		Update struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	var text strings.Builder
	for _, block := range p.Update.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	parent, child := c.childSession(session)
	if child == nil {
		return nil
	}
	if text.Len() > 0 {
		message := Update{SessionId: sdk.SessionId(parent), Update: sdk.SessionUpdate{
			AgentMessageChunk: &sdk.SessionUpdateAgentMessageChunk{
				Content: sdk.TextBlock(text.String()),
			},
		}}
		message.Meta = map[string]any{"fiveleaf_subagent": session}
		c.handler.Update(message)
	}
	return nil
}

func (c *Client) cacheSessionUpdate(p Update) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.sessions[string(p.SessionId)]; s != nil {
		if list := p.Update.AvailableCommandsUpdate; list != nil {
			s.commands = sessionCommands(list.AvailableCommands)
		}
		if config := p.Update.ConfigOptionUpdate; config != nil {
			previous, _ := sessionModelState(s)
			previousMode, _ := sessionModeState(s)
			s.configOptions = config.ConfigOptions
			current, _ := sessionModelState(s)
			currentMode, _ := sessionModeState(s)
			if previous.Current != current.Current {
				s.modelRevision++
				s.usage = nil
			}
			if previousMode.Current != currentMode.Current {
				s.modeRevision++
			}
		}
		if mode := p.Update.CurrentModeUpdate; mode != nil {
			id := string(mode.CurrentModeId)
			state, _ := sessionModeState(s)
			generic := slices.ContainsFunc(state.GenericAvailable, func(choice ModeChoice) bool { return choice.ID == id })
			if option := thinkingConfigOption(s.configOptions); option != nil && modelConfigHasValue(option, id) && !generic {
				option.CurrentValue = sdk.SessionConfigValueId(id)
				s.modeRevision++
			}
			if generic || len(state.GenericAvailable) == 0 {
				s.currentMode = id
				s.legacyModeRevision++
			}
		}
		if usage := p.Update.UsageUpdate; usage != nil {
			if usage.Used < 0 || usage.Size <= 0 {
				return false
			}
			state := ReportedUsage(usage)
			s.usage = &state
			s.usageRevision++
		}
		update := p.Update
		if watch := s.promptIdle; watch != nil && (update.AgentMessageChunk != nil || update.AgentThoughtChunk != nil ||
			update.ToolCall != nil || update.ToolCallUpdate != nil || update.Plan != nil || update.UsageUpdate != nil) {
			watch.deadline = time.Now().Add(watch.timeout)
		}
	}
	return true
}

type legacyModelUpdate struct{ SessionID, CurrentModelID string }

type earlySessionUpdate struct {
	update Update
	legacy *legacyModelUpdate
}

func (c *Client) updateLegacyModel(update legacyModelUpdate) error {
	c.updateMu.Lock()
	defer c.updateMu.Unlock()
	if c.ctx.Err() != nil {
		return nil
	}
	c.mu.Lock()
	_, known := c.sessions[update.SessionID]
	c.mu.Unlock()
	if known {
		c.deliverLegacyModel(update)
		return nil
	}
	if c.creating && len(c.early) < 64 {
		c.early = append(c.early, earlySessionUpdate{legacy: &update})
		return nil
	}
	return ErrUnknownSession
}

func (c *Client) deliverLegacyModel(update legacyModelUpdate) {
	c.mu.Lock()
	s := c.sessions[update.SessionID]
	if s.currentModel != update.CurrentModelID {
		s.modelRevision++
		s.usage = nil
	}
	s.currentModel = update.CurrentModelID
	notification := legacyModelNotification(update.SessionID, s)
	c.mu.Unlock()
	// Notify the UI without caching this synthesized selector: the peer still
	// needs session/set_model rather than session/set_config_option.
	c.handler.Update(notification)
}

func (c *Client) permission(ctx context.Context, p PermissionRequest) (sdk.RequestPermissionResponse, error) {
	if err := c.checkSession(string(p.SessionId)); err != nil {
		return sdk.RequestPermissionResponse{}, err
	}
	if len(p.Options) == 0 {
		return sdk.RequestPermissionResponse{}, errors.New("permission request has no options")
	}
	permissionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	wait := &permissionWait{cancel: cancel}
	c.mu.Lock()
	s := c.sessions[string(p.SessionId)]
	s.permissions[wait] = struct{}{}
	cancelled := s.cancelled
	c.mu.Unlock()
	if cancelled {
		cancel()
	}
	defer func() {
		c.mu.Lock()
		delete(s.permissions, wait)
		if watch := s.promptIdle; watch != nil && len(s.permissions) == 0 {
			watch.deadline = time.Now().Add(watch.timeout)
			watch.timer.Reset(watch.timeout)
		}
		c.mu.Unlock()
	}()
	if permissionCtx.Err() != nil {
		return sdk.RequestPermissionResponse{Outcome: CancelledPermission()}, nil
	}
	outcome, err := c.handler.RequestPermission(permissionCtx, p)
	if permissionCtx.Err() != nil || errors.Is(err, context.Canceled) {
		return sdk.RequestPermissionResponse{Outcome: CancelledPermission()}, nil
	}
	if err != nil {
		return sdk.RequestPermissionResponse{}, err
	}
	if outcome.Cancelled != nil && outcome.Selected == nil {
		return sdk.RequestPermissionResponse{Outcome: CancelledPermission()}, nil
	}
	if outcome.Selected != nil && outcome.Cancelled == nil {
		for _, option := range p.Options {
			if option.OptionId == outcome.Selected.OptionId {
				return sdk.RequestPermissionResponse{Outcome: SelectedPermission(string(option.OptionId))}, nil
			}
		}
	}
	return sdk.RequestPermissionResponse{}, errors.New("permission result does not select an offered option")
}

func (c *Client) read(ctx context.Context, p ReadRequest) (sdk.ReadTextFileResponse, error) {
	if err := c.checkSession(string(p.SessionId)); err != nil {
		return sdk.ReadTextFileResponse{}, err
	}
	if p.Line != nil && *p.Line < 1 || p.Limit != nil && *p.Limit < 0 {
		return sdk.ReadTextFileResponse{}, errors.New("invalid text line range")
	}
	path, err := c.ResolvePath(p.Path)
	if err != nil {
		return sdk.ReadTextFileResponse{}, err
	}
	line, limit := p.Line, p.Limit
	p.Path, p.Line, p.Limit = path, nil, nil
	ctx, cancel := c.callbackContext(ctx, string(p.SessionId))
	defer cancel()
	if err := ctx.Err(); err != nil {
		return sdk.ReadTextFileResponse{}, err
	}
	text, err := c.handler.ReadTextFile(ctx, p)
	if err != nil {
		return sdk.ReadTextFileResponse{}, err
	}
	if len(text) > MaxTextBytes {
		return sdk.ReadTextFileResponse{}, ErrTextTooLarge
	}
	encoded, _ := json.Marshal(text)
	if len(encoded) > MaxMessageBytes-1024 {
		return sdk.ReadTextFileResponse{}, ErrMessageTooLarge
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, '\x00') {
		return sdk.ReadTextFileResponse{}, errors.New("file is not UTF-8 text")
	}
	if line != nil || limit != nil {
		text = textLines(text, line, limit)
	}
	return sdk.ReadTextFileResponse{Content: text}, nil
}

func (c *Client) write(ctx context.Context, p WriteRequest) (sdk.WriteTextFileResponse, error) {
	if err := c.checkSession(string(p.SessionId)); err != nil {
		return sdk.WriteTextFileResponse{}, err
	}
	if len(p.Content) > MaxTextBytes {
		return sdk.WriteTextFileResponse{}, ErrTextTooLarge
	}
	if !utf8.ValidString(p.Content) || strings.ContainsRune(p.Content, '\x00') {
		return sdk.WriteTextFileResponse{}, errors.New("content is not UTF-8 text")
	}
	path, err := c.ResolvePath(p.Path)
	if err != nil {
		return sdk.WriteTextFileResponse{}, err
	}
	p.Path = path
	ctx, cancel := c.callbackContext(ctx, string(p.SessionId))
	defer cancel()
	if err := ctx.Err(); err != nil {
		return sdk.WriteTextFileResponse{}, err
	}
	return sdk.WriteTextFileResponse{}, c.handler.WriteTextFile(ctx, p)
}

func (c *Client) callbackContext(parent context.Context, sessionID string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	stopClient := context.AfterFunc(c.ctx, cancel)
	if c.ctx.Err() != nil {
		cancel()
	}
	c.mu.Lock()
	session := c.sessions[sessionID]
	var stop *stoppablePrompt
	if session != nil {
		stop = session.promptStop
	}
	c.mu.Unlock()
	if stop == nil {
		return ctx, func() { stopClient(); cancel() }
	}
	stopPrompt := context.AfterFunc(stop.ctx, cancel)
	if stop.ctx.Err() != nil {
		cancel()
	}
	return ctx, func() {
		stopClient()
		stopPrompt()
		cancel()
	}
}

func textLines(text string, line, limit *int) string {
	start := 1
	if line != nil {
		start = *line
	}
	for n := 1; n < start; n++ {
		_, rest, found := strings.Cut(text, "\n")
		if !found {
			return ""
		}
		text = rest
	}
	if limit == nil {
		return text
	}
	if *limit == 0 {
		return ""
	}
	end := 0
	for n := 0; n < *limit; n++ {
		i := strings.IndexByte(text[end:], '\n')
		if i == -1 {
			return text
		}
		end += i + 1
	}
	return text[:end]
}

// ResolvePath accepts paths within this workspace, resolves existing symlinks,
// and also handles new files by resolving their closest existing parent.
// Call again immediately before using a path if it waited on a UI interaction.
func (c *Client) ResolvePath(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, '\x00') {
		return "", errors.New("ACP file path must be absolute")
	}
	path = filepath.Clean(path)
	probe := path
	var suffix []string
	for {
		_, err := os.Lstat(probe)
		if err == nil {
			resolved, err := filepath.EvalSymlinks(probe)
			if err != nil {
				return "", fmt.Errorf("resolve ACP path: %w", err)
			}
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			rel, err := filepath.Rel(c.root, resolved)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return "", errors.New("ACP file path is outside the workspace")
			}
			if rel == "." {
				return "", errors.New("ACP file path names the workspace directory")
			}
			// Git metadata is not editor document content and may configure hooks.
			for _, part := range strings.Split(rel, string(filepath.Separator)) {
				if strings.EqualFold(part, ".git") {
					return "", errors.New("ACP file access to .git is not supported")
				}
			}
			if info, err := os.Stat(resolved); err == nil && !info.Mode().IsRegular() {
				return "", errors.New("ACP path is not a regular file")
			}
			return resolved, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", errors.New("cannot resolve ACP file path")
		}
		suffix = append(suffix, filepath.Base(probe))
		probe = parent
	}
}
