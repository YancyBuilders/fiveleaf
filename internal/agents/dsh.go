package agents

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/klauspost/compress/zstd"
)

func dshFiles(env *Env) []File {
	root := filepath.Join(env.Home, ".dsh", "sessions")
	projects, _ := os.ReadDir(root)
	var result []File
	for _, project := range projects {
		if !project.IsDir() {
			continue
		}
		dir := filepath.Join(root, project.Name())
		sessions, _ := os.ReadDir(dir)
		for _, session := range sessions {
			if session.IsDir() {
				result = append(result, File{Path: filepath.Join(dir, session.Name(), "session.v4.jsonl.zstd")})
			}
		}
	}
	return result
}

func dshDecoder(file *os.File) (*zstd.Decoder, error) {
	return zstd.NewReader(file, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20), zstd.WithDecoderLowmem(true))
}

func readDSH(path string) (Session, bool) {
	session := Session{Harness: DSH}
	file, err := os.Open(path)
	if err != nil {
		return session, false
	}
	defer file.Close()
	decoder, err := dshDecoder(file)
	if err != nil {
		return session, false
	}
	defer decoder.Close()
	scanner := bufio.NewScanner(io.LimitReader(decoder, 256<<10))
	scanner.Buffer(nil, 256<<10)
	for scanner.Scan() {
		var entry struct {
			Type, ID, Cwd string
			Data          struct {
				Content json.RawMessage
				Title   string
			}
		}
		if json.Unmarshal(scanner.Bytes(), &entry) != nil {
			continue
		}
		switch entry.Type {
		case "session":
			session.ID, session.Dir = entry.ID, entry.Cwd
		case "user/message":
			if session.Prompt == "" {
				session.Prompt = promptOf(entry.Data.Content)
			}
		case "session/title":
			session.Title = oneLine(entry.Data.Title)
		}
		if session.Title != "" || session.Prompt != "" {
			break
		}
	}
	return session, session.ID != "" && (session.Title != "" || session.Prompt != "")
}

func (reader *handoffReader) dshRecord(data []byte) {
	var event struct {
		Type string
		Time int64
		Data struct {
			Content            json.RawMessage
			Role, Name, CallID string
			Message            handoffEnvelope
		}
	}
	if json.Unmarshal(data, &event) != nil {
		reader.truncated = true
		return
	}
	message := event.Data.Message
	stamp := time.UnixMilli(event.Time)
	switch event.Type {
	case "user/message":
		if event.Data.Role == "user" {
			reader.message(handoffEnvelope{Role: "user", Content: event.Data.Content}, 0, "")
		}
	case "assistant/message":
		if message.Role == "assistant" {
			reader.message(message, 0, "")
		}
	case "tool/call":
		reader.startTool("", event.Data.CallID, event.Data.Name, stamp)
	case "tool/result":
		reader.endTool("", message.ToolCallID, handoffOutput(message.Content), message.IsError, stamp)
	}
}
