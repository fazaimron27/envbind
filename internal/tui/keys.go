package tui

import "charm.land/bubbles/v2/key"

type keyMap struct {
	Up, Down, Open, New, Delete, Edit, Back, Reveal, Save, Confirm, Cancel, Quit, Sync key.Binding
}

var keys = keyMap{
	Up:      key.NewBinding(key.WithKeys("k", "up"), key.WithHelp("k/up", "move up")),
	Down:    key.NewBinding(key.WithKeys("j", "down"), key.WithHelp("j/down", "move down")),
	Open:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open/deploy")),
	New:     key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "stash")),
	Delete:  key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "burn")),
	Edit:    key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit")),
	Back:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	Reveal:  key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "peek")),
	Save:    key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "save")),
	Confirm: key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "burn")),
	Cancel:  key.NewBinding(key.WithKeys("n", "esc"), key.WithHelp("n/esc", "keep")),
	Quit:    key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	Sync:    key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sync")),
}
