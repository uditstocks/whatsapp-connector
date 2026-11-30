package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store keeps the messages of the one selected group in a local SQLite file.
type Store struct {
	db *sql.DB
}

// Msg is one saved WhatsApp message.
type Msg struct {
	ID         string
	Time       time.Time
	SenderJID  string
	SenderName string
	Kind       string // text, image, video, voice note, document, ...
	Text       string
	ReplyTo    string
	Edited     bool

	// Filled in by queries: the message this one replies to (if we have it).
	ReplyName string
	ReplyText string
}

const schema = `
CREATE TABLE IF NOT EXISTS messages (
	id          TEXT PRIMARY KEY,
	ts          INTEGER NOT NULL,
	sender_jid  TEXT NOT NULL DEFAULT '',
	sender_name TEXT NOT NULL DEFAULT '',
	kind        TEXT NOT NULL DEFAULT 'text',
	text        TEXT NOT NULL DEFAULT '',
	reply_to    TEXT NOT NULL DEFAULT '',
	edited      INTEGER NOT NULL DEFAULT 0,
	deleted     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_messages_ts ON messages(ts);
`

func sqliteDSN(path string, pragmas ...string) string {
	dsn := "file:" + filepath.ToSlash(path)
	for i, p := range pragmas {
		if i == 0 {
			dsn += "?"
		} else {
			dsn += "&"
		}
		dsn += "_pragma=" + p
	}
	return dsn
}

func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", sqliteDSN(path, "journal_mode(WAL)", "busy_timeout(5000)", "synchronous(NORMAL)"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer, plenty fast for a single group
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("creating tables: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Save stores a message. Saving the same message twice (history + live) is harmless.
// Returns true if it was new.
func (s *Store) Save(m Msg) (bool, error) {
	res, err := s.db.Exec(`INSERT INTO messages (id, ts, sender_jid, sender_name, kind, text, reply_to)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING`,
		m.ID, m.Time.Unix(), m.SenderJID, m.SenderName, m.Kind, m.Text, m.ReplyTo)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) Edit(id, newText string) error {
	_, err := s.db.Exec(`UPDATE messages SET text = ?, edited = 1 WHERE id = ? AND deleted = 0`, newText, id)
	return err
}

// Delete honours "delete for everyone": the text is removed, not just hidden.
func (s *Store) Delete(id string) error {
	_, err := s.db.Exec(`UPDATE messages SET text = '', deleted = 1 WHERE id = ?`, id)
	return err
}

func (s *Store) Clear() error {
	_, err := s.db.Exec(`DELETE FROM messages`)
	return err
}

type Stats struct {
	Count          int
	Oldest, Newest time.Time
}

func (s *Store) Stats() (Stats, error) {
	var st Stats
	var oldest, newest sql.NullInt64
	err := s.db.QueryRow(`SELECT COUNT(*), MIN(ts), MAX(ts) FROM messages WHERE deleted = 0`).Scan(&st.Count, &oldest, &newest)
	if oldest.Valid {
		st.Oldest = time.Unix(oldest.Int64, 0)
		st.Newest = time.Unix(newest.Int64, 0)
	}
	return st, err
}

type SenderCount struct {
	Name  string
	Count int
	Last  time.Time
}

func (s *Store) Senders(limit int) ([]SenderCount, error) {
	rows, err := s.db.Query(`SELECT sender_name, COUNT(*), MAX(ts) FROM messages
		WHERE deleted = 0 GROUP BY sender_name ORDER BY COUNT(*) DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SenderCount
	for rows.Next() {
		var sc SenderCount
		var last int64
		if err := rows.Scan(&sc.Name, &sc.Count, &last); err != nil {
			return nil, err
		}
		sc.Last = time.Unix(last, 0)
		out = append(out, sc)
	}
	return out, rows.Err()
}

// Query describes a search or a time-range fetch.
type Query struct {
	Words  []string  // any of these words (more matches rank higher); empty = no word filter
	Sender string    // part of the sender's name; empty = anyone
	Since  time.Time // zero = no lower bound
	Until  time.Time // zero = no upper bound
	Limit  int
}

const msgColumns = `m.id, m.ts, m.sender_jid, m.sender_name, m.kind, m.text, m.reply_to, m.edited,
	COALESCE(r.sender_name, ''), COALESCE(r.text, '')`

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// Find returns matching messages in time order, plus the total number that matched.
// With words, the best matches are kept; without words, the newest ones are kept.
func (s *Store) Find(q Query) ([]Msg, int, error) {
	where := []string{"m.deleted = 0"}
	var args []any
	if q.Sender != "" {
		where = append(where, `m.sender_name LIKE ? ESCAPE '\'`)
		args = append(args, escapeLike(q.Sender))
	}
	if !q.Since.IsZero() {
		where = append(where, "m.ts >= ?")
		args = append(args, q.Since.Unix())
	}
	if !q.Until.IsZero() {
		where = append(where, "m.ts <= ?")
		args = append(args, q.Until.Unix())
	}

	score := "0"
	var scoreArgs []any
	if len(q.Words) > 0 {
		parts := make([]string, len(q.Words))
		for i, w := range q.Words {
			parts[i] = `(CASE WHEN m.text LIKE ? ESCAPE '\' THEN 1 ELSE 0 END)`
			scoreArgs = append(scoreArgs, escapeLike(w))
		}
		score = strings.Join(parts, " + ")
	}

	inner := fmt.Sprintf(`SELECT m.*, (%s) AS score FROM messages m WHERE %s`, score, strings.Join(where, " AND "))
	innerArgs := append(append([]any{}, scoreArgs...), args...)
	filter := ""
	if len(q.Words) > 0 {
		filter = "WHERE score > 0"
	}

	var total int
	if err := s.db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM (%s) %s`, inner, filter), innerArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}

	order := "m.ts DESC"
	if len(q.Words) > 0 {
		order = "m.score DESC, m.ts DESC"
	}
	sqlText := fmt.Sprintf(`SELECT %s FROM (SELECT * FROM (%s) %s) m
		LEFT JOIN messages r ON r.id = m.reply_to AND m.reply_to != '' AND r.deleted = 0
		ORDER BY %s LIMIT ?`, msgColumns, inner, filter, order)
	rows, err := s.db.Query(sqlText, append(innerArgs, q.Limit)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []Msg
	for rows.Next() {
		var m Msg
		var ts int64
		var edited int
		if err := rows.Scan(&m.ID, &ts, &m.SenderJID, &m.SenderName, &m.Kind, &m.Text, &m.ReplyTo, &edited, &m.ReplyName, &m.ReplyText); err != nil {
			return nil, 0, err
		}
		m.Time = time.Unix(ts, 0)
		m.Edited = edited == 1
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	// Show results oldest -> newest so the conversation reads naturally.
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out, total, nil
}
