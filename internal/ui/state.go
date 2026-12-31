// Package ui keeps window transitions independent of Win32 message delivery.
package ui

import "htmltoxls/core"

type State struct {
	Input, Output, Line1, Line2 string
	Busy, Failed                bool
	Job                         uintptr
}

func (s *State) Reset() {
	if s.Busy {
		return
	}
	s.Failed = false
	s.Line1 = "准备就绪"
	s.Line2 = "请选择一个 HTML 文件"
	if s.Input != "" {
		s.Line2 = "确认输出路径后即可开始转换"
	}
}
func (s *State) Select(path string) {
	if s.Busy || path == "" {
		return
	}
	s.Input = path
	s.Output = core.DefaultPath(path)
	s.Reset()
}
func (s *State) Edit(path string) {
	if !s.Busy {
		s.Output = path
		s.Reset()
	}
}
func (s *State) CanStart() bool {
	return !s.Busy && core.ValidPath(s.Input) && core.ValidPath(s.Output)
}
func (s *State) Fail(reason string) {
	if !s.Busy {
		s.Line1 = "无法转换"
		s.Line2 = reason
		s.Failed = true
	}
}
func (s *State) Multiple() {
	if s.Busy {
		return
	}
	if s.Input == "" {
		s.Fail("请一次只拖入一个文件，当前尚未选择文件")
	} else {
		s.Fail("请一次只拖入一个文件，已保留原选择")
	}
}
func (s *State) Start() bool {
	if !s.CanStart() {
		return false
	}
	if !core.ValidOutput(s.Output) {
		s.Fail("请使用 .xls 作为输出文件扩展名")
		return false
	}
	s.Busy = true
	s.Failed = false
	s.Job++
	s.Line1 = "正在转换…"
	s.Line2 = "完成前请勿关闭窗口"
	return true
}

// Cancelling the overwrite prompt restores the previous status while
// keeping the job number reserved for any late notifications.
func (s *State) Cancel(job uintptr, previous State) {
	if s.Busy && job == s.Job {
		*s = previous
		s.Job = job
	}
}

func (s *State) Finish(job uintptr, r core.Report, err error) {
	if !s.Busy || job != s.Job {
		return
	}
	s.Busy = false
	if err != nil {
		s.Fail(err.Error())
		return
	}
	s.Line1 = "转换完成　" + r.Summary()
	s.Line2 = r.Reasons()
}
