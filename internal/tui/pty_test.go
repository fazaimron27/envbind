package tui

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/creack/pty"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/store"
)

func TestTUIOverPTYCreatesAndSavesBinding(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatalf("pty: %v", err)
	}
	defer ptmx.Close()
	defer tty.Close()

	st := store.NewMemory()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	prog := tea.NewProgram(NewWithOptions(st, "", nil), tea.WithInput(tty), tea.WithOutput(tty), tea.WithContext(ctx))
	go func() { _, _ = io.Copy(io.Discard, ptmx) }()
	done := make(chan error, 1)
	go func() {
		_, err := prog.Run()
		done <- err
	}()

	time.Sleep(250 * time.Millisecond)
	for _, chunk := range []string{"n", "dev", "\x01", "API_KEY", "\t", "secret", "\x13"} {
		if _, err := ptmx.Write([]byte(chunk)); err != nil {
			t.Fatalf("write %q: %v", chunk, err)
		}
		time.Sleep(80 * time.Millisecond)
	}

	deadline := time.Now().Add(4 * time.Second)
	for {
		b, err := st.Load(context.Background(), "dev")
		if err == nil && b.Keys["API_KEY"] == "secret" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("binding not saved over PTY: %+v err=%v", b, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := ptmx.Write([]byte("q")); err != nil {
		t.Fatalf("quit write: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("program exited with error: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("program did not exit after q")
	}
}
