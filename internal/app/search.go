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
	// next is the line the next page ends before (looking back) or starts
	// at (looking forward).
	next int
}

// search looks for query from the cursor, back or forward, and moves the
// cursor to the first match, which may be on the cursor's own row.
func (m *Model) search(query string, back bool) {
	c := m.copy
	m.find = nil
	row, col := c.cur.row, c.cur.col
	if back {
		if at, ok := match(m.rowText(row).Text, query, func(at int) bool { return at < col }, true); ok {
			m.jump(pos{row, at})
			return
		}
		for r := min(row-1, m.lastRow()); r >= c.base; r-- {
			if at, ok := match(m.rowText(r).Text, query, anyCol, true); ok {
				m.jump(pos{r, at})
				return
			}
		}
		m.findPage(&findJob{query: query, back: true, next: min(row, c.base)})
		return
	}
	if at, ok := match(m.rowText(row).Text, query, func(at int) bool { return at > col }, false); ok {
		m.jump(pos{row, at})
		return
	}
	if row+1 < c.base {
		m.findPage(&findJob{query: query, next: row + 1})
		return
	}
	m.findOnScreen(query, row+1)
}

func anyCol(int) bool { return true }

// findOnScreen looks forward through the frozen screen from line row.
func (m *Model) findOnScreen(query string, row int) {
	for r := max(row, m.copy.base); r <= m.lastRow(); r++ {
		if at, ok := match(m.rowText(r).Text, query, anyCol, false); ok {
			m.jump(pos{r, at})
			return
		}
	}
	m.notice = "No match for " + query
}

// findPage asks for the next page of history a search looks through.
func (m *Model) findPage(job *findJob) {
	_, tabH := m.termArea()
	page := 2 * tabH
	base := m.copy.base
	from, to := job.next, min(job.next+page, base)
	if job.back {
		if job.next <= m.oldest() {
			m.notice = "No match for " + job.query
			return
		}
		from, to = max(job.next-page, m.oldest()), job.next
	} else if from >= base {
		m.findOnScreen(job.query, base)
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
			if at, ok := match(rows[i].Text, job.query, anyCol, true); ok {
				m.jump(pos{msg.From + i, at})
				return
			}
		}
		job.next = msg.From
	} else {
		for i, row := range rows {
			if at, ok := match(row.Text, job.query, anyCol, false); ok {
				m.jump(pos{msg.From + i, at})
				return
			}
		}
		job.next = msg.From + max(len(rows), 1)
	}
	m.findPage(job)
}

// jump moves the cursor to a match and the view to put it in the middle.
func (m *Model) jump(p pos) {
	_, tabH := m.termArea()
	m.copy.cur = p
	m.scroll.top = p.row - tabH/2
	m.showCursor()
	m.fetch()
}

// match finds query in text at a column ok accepts, the last such when
// looking back, and gives its column. A query without capitals ignores case.
func match(text, query string, ok func(col int) bool, last bool) (col int, found bool) {
	if !strings.ContainsFunc(query, unicode.IsUpper) {
		text, query = strings.ToLower(text), strings.ToLower(query)
	}
	if query == "" {
		return 0, false
	}
	found = false
	for i := 0; i <= len(text)-len(query); {
		j := strings.Index(text[i:], query)
		if j < 0 {
			break
		}
		at := ansi.StringWidth(text[:i+j])
		if ok(at) {
			col, found = at, true
			if !last {
				return col, true
			}
		}
		i += j + 1
	}
	return col, found
}
