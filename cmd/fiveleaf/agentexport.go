package main

import (
	"cmp"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"fiveleaf/internal/bg"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func (message *agentMessage) exportable() bool {
	return message != nil && (message.role == "user" || message.role == "assistant" || message.role == "commentary") &&
		strings.TrimSpace(message.text) != ""
}

func (a *app) chatExportButton(c *ui.Context, chat *agentChat, height, size float32) {
	enabled := slices.ContainsFunc(chat.messages, (*agentMessage).exportable)
	button := a.iconButton(c.Key("export-chat"), iconDownload, locales.AgentChatExport(), false).Absolute().
		Right(a.pal.metricsOr().pad+size).Top((height-size)/2).Size(size, size).Disabled(!enabled).Cursor(ui.CursorPointer)
	if button.Clicked() {
		a.exportChat(chat)
	}
}

func (a *app) exportChat(chat *agentChat) {
	title := cmp.Or(chat.transcriptTitle(), locales.AgentThreadTitle())
	heading := "# " + title + "\n"
	if chat.continuation != nil && chat.continuation.truncated {
		heading += "\n> " + locales.SessionsContinuePartial() + "\n"
	}
	parts := []io.Reader{strings.NewReader(heading)}
	user, assistant := locales.AgentYou(), locales.AgentTitle()
	for _, message := range chat.messages {
		if !message.exportable() {
			continue
		}
		author := assistant
		if message.role == "user" {
			author = user
		}
		parts = append(parts, strings.NewReader("\n## "+author+"\n\n"), strings.NewReader(message.text), strings.NewReader("\n"))
	}
	if len(parts) == 1 {
		return
	}
	name := "fiveleaf"
	if slug := strings.Trim(markdownSlug(title), "-_"); slug != "" {
		name += "-" + slug
	}
	a.host.exportAs(filepath.Join(a.root, name+".md"), "md", func(path string) {
		if path == "" {
			return
		}
		bg.Go(func() {
			err := writePrivateExport(path, io.MultiReader(parts...))
			a.post(func() {
				if err != nil {
					a.fail("%s", locales.FailSave(filepath.Base(path), err.Error()))
					return
				}
				a.tell(note{message: locales.AgentChatExported(filepath.Base(path))})
			})
		})
	})
}

func writePrivateExport(path string, contents io.Reader) error {
	return streamPrivateExport(path, func(output io.Writer) error {
		_, err := io.Copy(output, contents)
		return err
	})
}

func streamPrivateExport(path string, write func(io.Writer) error) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".fiveleaf-export-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = write(file)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	return err
}
