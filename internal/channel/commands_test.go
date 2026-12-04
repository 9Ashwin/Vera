package channel

import "testing"

func TestParseAndLooksLikeCommand(t *testing.T) {
	cases := []struct {
		input   string
		wantOK  bool
		wantCmd string
		wantArg string
	}{
		{"/help", true, CmdHelp, ""},
		{"  /HELP  ", true, CmdHelp, ""},
		{"/info", true, CmdInfo, ""},
		{"/clear", true, CmdClear, ""},
		{"/stop", true, CmdStop, ""},
		{"/human reason here", true, CmdHuman, "reason here"},
		{"/api/v1/orders", false, "", ""},
		{"/etc/passwd", false, "", ""},
		{"/unknown command", false, "", ""},
		{"hello world", false, "", ""},
		{"", false, "", ""},
	}
	for _, tc := range cases {
		cmd, arg, ok := ParseCommand(tc.input)
		if ok != tc.wantOK || cmd != tc.wantCmd || arg != tc.wantArg {
			t.Fatalf("ParseCommand(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.input, cmd, arg, ok, tc.wantCmd, tc.wantArg, tc.wantOK)
		}
		if LooksLikeCommand(tc.input) != tc.wantOK {
			t.Fatalf("LooksLikeCommand(%q) = %v, want %v", tc.input, !tc.wantOK, tc.wantOK)
		}
	}

	if CommandHelpText("en") == "" || CommandHelpText("zh") == "" {
		t.Fatal("expected non-empty command help text")
	}
}
