package ui

import (
	"errors"
	"htmltoxls/core"
	"testing"
)

func TestCancelOverwrite(t *testing.T) {
	var s State
	s.Select("FAKE.html")
	s.Fail("FAKE previous status")
	previous := s
	if !s.Start() {
		t.Fatal(s)
	}
	id := s.Job
	s.Cancel(id, previous)
	previous.Job = id
	if s != previous || !s.Start() || s.Job == id {
		t.Fatal(s)
	}
	current := s
	s.Cancel(id, previous)
	if s != current {
		t.Fatal("late cancellation changed the new job")
	}
}

func TestTransitions(t *testing.T) {
	var s State
	s.Reset()
	s.Multiple()
	if s.CanStart() || !s.Failed {
		t.Fatal(s)
	}
	s.Select("FAKE.html")
	s.Edit("FAKE.x")
	if s.Start() || !s.Failed {
		t.Fatal(s)
	}
	s.Edit("FAKE.xls")
	if s.Failed || !s.Start() {
		t.Fatal(s)
	}
	original := s
	s.Multiple()
	s.Select("FAKE2.html")
	s.Edit("")
	s.Finish(0, core.Report{}, nil)
	if s != original {
		t.Fatal(s)
	}
	s.Finish(1, core.Report{}, errors.New("FAKE failure"))
	if s.Busy || !s.Failed {
		t.Fatal(s)
	}
	s.Select("")
	if !s.Failed {
		t.Fatal("cancel")
	}
	s.Edit("")
	if s.CanStart() || s.Failed {
		t.Fatal(s)
	}
	s.Select("FAKE2.html")
	s.Start()
	s.Finish(2, core.Report{Rows: 10}, nil)
	original = s
	s.Finish(2, core.Report{}, errors.New("duplicate"))
	if s != original {
		t.Fatal(s)
	}
	s.Edit("new.xls")
	if s.Line1 == original.Line1 {
		t.Fatal(s)
	}
}
