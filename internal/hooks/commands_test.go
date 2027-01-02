package hooks

import (
	"reflect"
	"strings"
	"testing"
)

func TestShellBlocks(t *testing.T) {
	md := "Listo. Ahora:\n\n```\ngit pull --ff-only\nscripts/tag-release.sh 1.17.0\n```\n\n" +
		"Config:\n```yaml\nports:\n  web: 3000\n```\n" +
		"Untagged YAML:\n```\nworktree:\n  setup: npm i\n```\n" +
		"Go:\n```\nfunc main() {\n}\n```\n" +
		"Console:\n```console\n$ npm test\n> ok 12 tests\n$ npm run build\n```\n" +
		"Bash with a comment:\n```bash\n# from ~/Dev/agenterm\ncd ~/Dev/agenterm && FOO=1 make   \n\n```\n" +
		"Again:\n```sh\ngit pull --ff-only\nscripts/tag-release.sh 1.17.0\n```\n"
	want := []string{
		"git pull --ff-only\nscripts/tag-release.sh 1.17.0",
		"npm test\nnpm run build",
		"# from ~/Dev/agenterm\ncd ~/Dev/agenterm && FOO=1 make",
	}
	if got := ShellBlocks(md); !reflect.DeepEqual(got, want) {
		t.Fatalf("ShellBlocks = %q\nwant %q", got, want)
	}
	if got := ShellBlocks("no code here, just `inline` text"); got != nil {
		t.Errorf("no blocks = %q", got)
	}
	// JSON and tilde fences.
	if got := ShellBlocks("~~~\n{\"a\": 1}\n~~~\n~~~zsh\nls -la\n~~~\n"); !reflect.DeepEqual(got, []string{"ls -la"}) {
		t.Errorf("tilde/json = %q", got)
	}
	// Untagged output, prose and file lists are not commands.
	for _, md := range []string{
		"```\nAll 12 tests passed\n```",
		"```\nok  \tgithub.com/x/y\t3.1s\nPASS\n```",
		"```\ninternal/daemon/suggest.go\ninternal/hooks/commands.go\n```",
		"```\nerror: something failed\n```",
		"```\nDone.\n```",
		"```\n12 passed, 3 failed\n```",
		"```\n3 files changed, 10 insertions(+), 2 deletions(-)\n```",
	} {
		if got := ShellBlocks(md); got != nil {
			t.Errorf("%q = %q, want none", md, got)
		}
	}
	// Bare words, ./scripts and .sh files still are.
	if got := ShellBlocks("```\nmake\n./run\nscripts/build.sh\n```"); !reflect.DeepEqual(got, []string{"make\n./run\nscripts/build.sh"}) {
		t.Errorf("bare commands = %q", got)
	}
	// pass and info are commands; a "$ " line inside a script isn't a prompt.
	if got := ShellBlocks("```\npass show github\ninfo ls\n```"); !reflect.DeepEqual(got, []string{"pass show github\ninfo ls"}) {
		t.Errorf("pass/info = %q", got)
	}
	if got := ShellBlocks("```bash\ncat <<EOF\n$ not a prompt\nEOF\n```"); !reflect.DeepEqual(got, []string{"cat <<EOF\n$ not a prompt\nEOF"}) {
		t.Errorf("heredoc = %q", got)
	}
	// A prompt in a shell-tagged (or untagged) block is a transcript: the
	// prompt goes, the output lines too.
	if got := ShellBlocks("```bash\n$ npm test\n> 12 passed\n% make\n```\n```\n$ ls -la\n```"); !reflect.DeepEqual(got, []string{"npm test\nmake", "ls -la"}) {
		t.Errorf("prompts = %q", got)
	}
	// Limits: five blocks at most, none over 4 KiB.
	var b strings.Builder
	for i := 0; i < 8; i++ {
		b.WriteString("```bash\necho " + strings.Repeat("x", i+1) + "\n```\n")
	}
	if got := ShellBlocks(b.String()); len(got) != maxSuggest {
		t.Errorf("limit: %d blocks", len(got))
	}
	if got := ShellBlocks("```bash\necho " + strings.Repeat("x", maxSuggestBytes) + "\n```\n"); got != nil {
		t.Errorf("oversized block kept")
	}
	// An unclosed block still counts up to the end.
	if got := ShellBlocks("```bash\nmake test"); !reflect.DeepEqual(got, []string{"make test"}) {
		t.Errorf("unclosed = %q", got)
	}
}

func TestCommands(t *testing.T) {
	stop := `{"hook_event_name":"Stop","last_assistant_message":"Done.\n\n` + "```bash\\nnpm run dev\\n```" + `"}`
	if got := Commands(AgentClaude, []byte(stop)); !reflect.DeepEqual(got, []string{"npm run dev"}) {
		t.Errorf("claude stop = %q", got)
	}
	if got := Commands(AgentClaude, []byte(`{"hook_event_name":"UserPromptSubmit","last_assistant_message":"`+"```bash\\nls\\n```"+`"}`)); got != nil {
		t.Errorf("claude prompt = %q", got)
	}
	codex := `{"type":"agent-turn-complete","last-assistant-message":"` + "```sh\\ngo test ./...\\n```" + `"}`
	if got := Commands(AgentCodex, []byte(codex)); !reflect.DeepEqual(got, []string{"go test ./..."}) {
		t.Errorf("codex = %q", got)
	}
	if got := Commands(AgentGemini, []byte(stop)); got != nil {
		t.Errorf("gemini = %q", got)
	}
	if got := Commands(AgentClaude, []byte("not json")); got != nil {
		t.Errorf("bad json = %q", got)
	}
}
