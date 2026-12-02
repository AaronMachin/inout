package app

// This file is copy mode's search: / looks back from the cursor, n looks
// further back and N forward again. History is read a page at a time and
// let go once looked through, so a search holds no more than a page.

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// findJob is a search waiting for its next page of history.
type findJob struct {
	id    string
	query string
	back  bool
	// next is the history row the next page ends before (looking back) or
	// starts at (looking forward).
	next int
}

// search looks for query from the cursor, back or forward, and moves the
// cursor to the first match.
func (m *Model) search(query string, back bool) {
	c := m.copy
	m.find = nil
	if m.scroll.hist < 0 {
		m.scroll.afterHist = append(m.scroll.afterHist, func() {
			if m.copy == c {
				m.search(query, back)
			}
		})
		return
	}
	hist, row := m.scroll.hist, c.cur.row
	if back {
		for r := min(row, len(c.snapText)) - 1; r >= 0; r-- {
			if col, ok := match(c.snapText[r].Text, query, true); ok {
				m.jump(pos{r, col})
				return
			}
		}
		m.findPage(&findJob{query: query, back: true, next: hist + min(row, 0)})
		return
	}
	if row < -1 {
		m.findPage(&findJob{query: query, next: hist + row + 1})
		return
	}
	m.findOnScreen(query, max(row+1, 0))
}

// findOnScreen looks forward through the frozen screen from row.
func (m *Model) findOnScreen(query string, row int) {
	for r := row; r < len(m.copy.snapText); r++ {
		if col, ok := match(m.copy.snapText[r].Text, query, false); ok {
			m.jump(pos{r, col})
			return
		}
	}
	m.notice = "No match for " + query
}

// findPage asks for the next page of history a search looks through.
func (m *Model) findPage(job *findJob) {
	_, tabH := m.tabArea()
	page := 2 * tabH
	from, to := job.next, min(job.next+page, m.scroll.hist)
	if job.back {
		if job.next <= 0 {
			m.notice = "No match for " + job.query
			return
		}
		from, to = max(job.next-page, 0), job.next
	} else if from >= m.scroll.hist {
		m.findOnScreen(job.query, 0)
		return
	}
	m.reqSeq++
	job.id = "find-" + strconv.Itoa(m.reqSeq)
	m.find = job
	m.send(protocol.Message{Type: protocol.TypeHistory, ID: job.id, Tab: m.scroll.tab, Plain: true, From: from, Count: to - from})
}

// searchReply looks through a page of history for the search waiting on it.
func (m *Model) searchReply(msg protocol.Message) {
	job := m.find
	m.find = nil
	if m.copy == nil {
		return
	}
	rows := msg.PlainLines
	if job.back {
		for i := len(rows) - 1; i >= 0; i-- {
			if col, ok := match(rows[i].Text, job.query, true); ok {
				m.jump(pos{msg.From + i - m.scroll.hist, col})
				return
			}
		}
		job.next = msg.From
	} else {
		for i, row := range rows {
			if col, ok := match(row.Text, job.query, false); ok {
				m.jump(pos{msg.From + i - m.scroll.hist, col})
				return
			}
		}
		job.next = msg.From + max(len(rows), 1)
	}
	m.findPage(job)
}

// jump moves the cursor to a match and the view to put it in the middle.
func (m *Model) jump(p pos) {
	_, tabH := m.tabArea()
	m.copy.cur = p
	m.scroll.back = max(min(tabH/2-p.row, m.scroll.hist), 0)
	m.showCursor()
	m.fetch()
}

// match finds query in text, the last match when looking back, and gives
// its column. A query without capitals ignores case.
func match(text, query string, last bool) (col int, ok bool) {
	if !strings.ContainsFunc(query, unicode.IsUpper) {
		text, query = strings.ToLower(text), strings.ToLower(query)
	}
	i := strings.Index(text, query)
	if last {
		i = strings.LastIndex(text, query)
	}
	if i < 0 {
		return 0, false
	}
	return ansi.StringWidth(text[:i]), true
}
