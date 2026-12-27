package keymap

import "slices"

// Action is something a key does. The ones that can be bound are named as in
// the config file.
type Action string

// The actions of [keys].
const (
	Down        Action = "down"
	Up          Action = "up"
	PageDown    Action = "page_down"
	PageUp      Action = "page_up"
	CodeLeft    Action = "code_left"
	CodeRight   Action = "code_right"
	Top         Action = "top"
	End         Action = "end"
	NextHeading Action = "next_heading"
	PrevHeading Action = "prev_heading"

	FindFile     Action = "find_file"
	FileTree     Action = "file_tree"
	NextTab      Action = "next_tab"
	PrevTab      Action = "prev_tab"
	CloseTab     Action = "close_tab"
	SortTabs     Action = "sort_tabs"
	MoveTabLeft  Action = "move_tab_left"
	MoveTabRight Action = "move_tab_right"
	OpenAll      Action = "open_all"
	CloseOthers  Action = "close_others"

	NextLink     Action = "next_link"
	PrevLink     Action = "prev_link"
	OpenInNewTab Action = "open_in_new_tab"
	Back         Action = "back"
	Forward      Action = "forward"
	ExpandAll    Action = "expand_all"
	CollapseAll  Action = "collapse_all"
	Search       Action = "search"
	Outline      Action = "outline"
	AddBookmark  Action = "add_bookmark"
	Bookmarks    Action = "bookmarks"
	Copy         Action = "copy"

	Edit     Action = "edit"
	Settings Action = "settings"
	Narrower Action = "narrower"
	Wider    Action = "wider"
	Commands Action = "commands"
	Keys     Action = "keys"
	WhatsNew Action = "whats_new"
	Quit     Action = "quit"
)

// The actions of the fixed keys, which the config file cannot change.
const (
	Open      Action = "open"
	Escape    Action = "escape"
	Interrupt Action = "interrupt"
)

// Section is what the actions are listed under.
type Section string

// The sections in the order that the actions are listed in.
const (
	Move            Section = "Move"
	Files           Section = "Files"
	Read            Section = "Read"
	EditAndSettings Section = "Edit and settings"
)

// Def is an action the config file can bind.
type Def struct {
	Action  Action
	Section Section
	// Keys are the default ones. An action without any is still found by its
	// name, and can be given a key.
	Keys []string
	// Does tells what the action does, as the screen writes it.
	Does string
}

// Name is the action's setting: keys.close_tab.
func (d Def) Name() string { return Table + "." + string(d.Action) }

// Table is the table of the config file that the keys are written in.
const Table = "keys"

// Defs are the actions that can be bound, in the order they are listed.
func Defs() []Def {
	return []Def{
		{Down, Move, []string{"j", "down"}, "Down one line"},
		{Up, Move, []string{"k", "up"}, "Up one line"},
		{PageDown, Move, []string{"space", "pgdown"}, "Down one page"},
		{PageUp, Move, []string{"b", "pgup"}, "Up one page"},
		{CodeLeft, Move, []string{"h", "left"}, "Scroll code left"},
		{CodeRight, Move, []string{"l", "right"}, "Scroll code right"},
		{Top, Move, []string{"g", "home"}, "Go to the top"},
		{End, Move, []string{"G", "end"}, "Go to the end"},
		{NextHeading, Move, []string{"]"}, "Next heading"},
		{PrevHeading, Move, []string{"["}, "Previous heading"},

		{FindFile, Files, []string{"P", "ctrl+p"}, "Find a file by name"},
		{FileTree, Files, []string{"f"}, "Browse files in a tree"},
		{NextTab, Files, []string{"tab"}, "Next tab"},
		{PrevTab, Files, []string{"shift+tab"}, "Previous tab"},
		{CloseTab, Files, []string{"x"}, "Close the tab"},
		{SortTabs, Files, []string{"s"}, "Switch the order of tabs"},
		{MoveTabLeft, Files, []string{"{"}, "Move the tab left"},
		{MoveTabRight, Files, []string{"}"}, "Move the tab right"},
		{OpenAll, Files, []string{}, "Open all other files"},
		{CloseOthers, Files, []string{}, "Close the other tabs"},

		{NextLink, Read, []string{"n"}, "Next link or toggle"},
		{PrevLink, Read, []string{"p"}, "Previous link or toggle"},
		{OpenInNewTab, Read, []string{"t", "ctrl+enter"}, "Open the link in a new tab"},
		{Back, Read, []string{"H"}, "Back"},
		{Forward, Read, []string{"L"}, "Forward"},
		{ExpandAll, Read, []string{"O"}, "Expand all details"},
		{CollapseAll, Read, []string{"C"}, "Collapse all details"},
		{Search, Read, []string{"/"}, "Search in the document"},
		{Outline, Read, []string{"o"}, "Outline"},
		{AddBookmark, Read, []string{"m"}, "Add a bookmark"},
		{Bookmarks, Read, []string{"'"}, "Bookmarks"},
		{Copy, Read, []string{"y"}, "Copy the selected text"},

		{Edit, EditAndSettings, []string{"e"}, "Open here in your editor"},
		{Settings, EditAndSettings, []string{","}, "Settings"},
		{Narrower, EditAndSettings, []string{"<"}, "Narrower text"},
		{Wider, EditAndSettings, []string{">"}, "Wider text"},
		{Commands, EditAndSettings, []string{":"}, "Find a command by name"},
		{Keys, EditAndSettings, []string{"?"}, "Keys"},
		{WhatsNew, EditAndSettings, []string{}, "What's new"},
		{Quit, EditAndSettings, []string{"q"}, "Quit"},
	}
}

// CommandDefs are the actions that can be found by name: those of Defs, and the
// one of a fixed key that acts on the text.
func CommandDefs() []Def {
	defs := Defs()
	at := slices.IndexFunc(defs, func(d Def) bool { return d.Action == PrevLink })
	return slices.Insert(defs, at+1, Def{Open, Read, []string{"enter"}, "Open the selected link or toggle"})
}

// FixedKey is a key the config file cannot give to another action.
type FixedKey struct {
	Key    string
	Action Action
	// Does goes on from the key: enter opens …
	Does string
}

// Fixed are the fixed keys. With them every popup can be used and left,
// whatever the config file says.
func Fixed() []FixedKey {
	return []FixedKey{
		{"enter", Open, "opens what is selected"},
		{"esc", Escape, "closes or cancels"},
		{"ctrl+c", Interrupt, "quits at once"},
	}
}
