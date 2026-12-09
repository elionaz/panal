// Package grokbot holds the skill that teaches Grok Bot to use panal:
// run the panal CLI on the user's Mac to see the projects, agents and
// sessions, and start agents with a task (each launch waits for the
// user's approval; see internal/daemon/launch.go).
package grokbot

import _ "embed"

//go:embed SKILL.md
var skill string

// Skill is the SKILL.md for Grok Bot (a Cursor-style agent skill).
func Skill() string { return skill }

// InstallPrompt is what the user tells Grok Bot once so it keeps the
// skill in its own store (synced to every machine it runs on).
const InstallPrompt = "On my Mac, run `panal grokbot skill` and save its output as a personal skill named panal (skills/panal/SKILL.md in my user store), exactly as printed."
