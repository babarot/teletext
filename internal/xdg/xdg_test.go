package xdg

import "testing"

func TestStateDir(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  Env
		want string
	}{
		{"the variable", Env{"HOME=/home/a", "XDG_STATE_HOME=/state"}, "/state/teletext"},
		{"not set", Env{"HOME=/home/a"}, "/home/a/.local/state/teletext"},
		{"empty", Env{"HOME=/home/a", "XDG_STATE_HOME="}, "/home/a/.local/state/teletext"},
		{"relative", Env{"HOME=/home/a", "XDG_STATE_HOME=state"}, "/home/a/.local/state/teletext"},
		{"set twice", Env{"XDG_STATE_HOME=/old", "XDG_STATE_HOME=/new"}, "/new/teletext"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := StateDir(tt.env)
			if err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestConfigDir(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  Env
		want string
	}{
		{"the variable", Env{"HOME=/home/a", "XDG_CONFIG_HOME=/config"}, "/config/teletext"},
		{"not set", Env{"HOME=/home/a", "XDG_STATE_HOME=/state"}, "/home/a/.config/teletext"},
		{"relative", Env{"HOME=/home/a", "XDG_CONFIG_HOME=config"}, "/home/a/.config/teletext"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ConfigDir(tt.env)
			if err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
	if got, err := ConfigDir(nil); err == nil {
		t.Errorf("without a home it is %q, want an error", got)
	}
}

// Without a home, a file must not end up in the folder teletext runs in.
func TestStateDirWithoutHome(t *testing.T) {
	for _, env := range []Env{nil, {"HOME="}, {"HOME=here"}} {
		if got, err := StateDir(env); err == nil {
			t.Errorf("StateDir(%q) = %q, want an error", env, got)
		}
	}
}
