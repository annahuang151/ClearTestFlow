package runner

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/golang-sql/sqlexp"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/microsoft/go-mssqldb"
	_ "github.com/microsoft/go-mssqldb/namedpipe"
	_ "github.com/microsoft/go-mssqldb/sharedmemory"
	_ "modernc.org/sqlite"

	"cleartestflow/internal/check"
	"cleartestflow/internal/store"
	"cleartestflow/internal/tmpl"
)

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type dbConn struct {
	kind string
	db   *sql.DB
	conn *sql.Conn
	tx   *sql.Tx
}

func (d *dbConn) begin(ctx context.Context) error {
	if d.tx != nil {
		return nil
	}
	tx, err := d.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	d.tx = tx
	return nil
}

func (d *dbConn) commit() error {
	if d.tx == nil {
		return nil
	}
	err := d.tx.Commit()
	d.tx = nil
	return err
}

func (d *dbConn) rollback() error {
	if d.tx == nil {
		return fmt.Errorf("no transaction")
	}
	err := d.tx.Rollback()
	d.tx = nil
	return err
}

func (d *dbConn) close() {
	if d.tx != nil {
		_ = d.tx.Rollback()
	}
	if d.conn != nil {
		d.conn.Close()
	}
	d.db.Close()
}

// OpenDB opens a connection described by an environment database entry.
func OpenDB(cfg store.M, scope *tmpl.Scope) (*dbConn, error) {
	driver := strings.ToLower(store.Str(cfg, "driver"))
	if driver == "" {
		driver = "sqlite"
	}
	password := ""
	if ps := store.Str(cfg, "passwordSecret"); ps != "" {
		password = scope.Secret[ps]
	}
	var name, dsn string
	var tries []string // other DSNs to try first (shared memory for a local SQL Server)
	switch driver {
	case "sqlite":
		p := store.Str(cfg, "path")
		if p == "" {
			p = store.Str(cfg, "database")
		}
		rp, err := scope.RenderStr(p)
		if err != nil {
			return nil, err
		}
		name, dsn = "sqlite", "file:"+filepathToURI(store.DataPath(rp))+"?_pragma=busy_timeout(5000)"
	case "mssql":
		name = "sqlserver"
		if cs := store.Str(cfg, "connectionString"); cs != "" {
			r, err := scope.RenderStr(cs)
			if err != nil {
				return nil, err
			}
			dsn = r
			if strings.Contains(strings.ToUpper(r), "DRIVER=") {
				dsn = "odbc:" + r
			}
		} else {
			server := store.Str(cfg, "server")
			if server == "" {
				server = "localhost"
			}
			host, instance, _ := strings.Cut(server, `\`)
			host = strings.Replace(host, ",", ":", 1)
			u := &url.URL{Scheme: "sqlserver", Host: host, Path: instance}
			q := url.Values{}
			if db := store.Str(cfg, "database"); db != "" {
				q.Set("database", db)
			}
			q.Set("TrustServerCertificate", "true")
			q.Set("dial timeout", "15")
			auth := store.Str(cfg, "auth")
			if auth == "" {
				auth = "windows"
			}
			if auth != "windows" {
				u.User = url.UserPassword(store.Str(cfg, "user"), password)
			}
			for _, opt := range strings.Split(store.Str(cfg, "options"), ";") {
				if k, v, ok := strings.Cut(opt, "="); ok && strings.TrimSpace(k) != "" {
					q.Set(strings.TrimSpace(k), strings.TrimSpace(v))
				}
			}
			u.RawQuery = q.Encode()
			dsn = u.String()
			if isLocalHost(host) && q.Get("protocol") == "" {
				// Shared memory needs neither TCP nor the SQL Browser service (often both off on a dev PC).
				q.Set("protocol", "lpc")
				u.RawQuery = q.Encode()
				tries = append(tries, u.String())
			}
		}
	case "postgres":
		name = "pgx"
		if cs := store.Str(cfg, "connectionString"); cs != "" {
			r, err := scope.RenderStr(cs)
			if err != nil {
				return nil, err
			}
			dsn = r
		} else {
			port := store.Str(cfg, "port")
			if port == "" {
				port = "5432"
			}
			server := store.Str(cfg, "server")
			if server == "" {
				server = "localhost"
			}
			u := &url.URL{Scheme: "postgres", Host: server + ":" + port, Path: "/" + store.Str(cfg, "database"),
				User: url.UserPassword(store.Str(cfg, "user"), password)}
			dsn = u.String()
		}
	default:
		return nil, fmt.Errorf("Unknown database driver '%s'", driver)
	}
	for _, t := range tries {
		if d, err := connect(name, t, 5*time.Second); err == nil {
			d.kind = driver
			return d, nil
		}
	}
	d, err := connect(name, dsn, 20*time.Second)
	if err != nil {
		return nil, err
	}
	d.kind = driver
	return d, nil
}

func connect(name, dsn string, timeout time.Duration) (*dbConn, error) {
	db, err := sql.Open(name, dsn)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &dbConn{db: db, conn: conn}, nil
}

func isLocalHost(host string) bool {
	h := strings.ToLower(host)
	if h == "" || h == "." || h == "localhost" || h == "(local)" || h == "127.0.0.1" {
		return true
	}
	name, _ := os.Hostname()
	return strings.EqualFold(host, name)
}

func filepathToURI(p string) string {
	return strings.ReplaceAll(p, `\`, "/")
}

// Ping runs SELECT 1 on a connection.
func Ping(cfg store.M, scope *tmpl.Scope) error {
	d, err := OpenDB(cfg, scope)
	if err != nil {
		return err
	}
	defer d.close()
	var x any
	return d.conn.QueryRowContext(context.Background(), "SELECT 1").Scan(&x)
}

// Schema returns {table: [columns]} of a connection.
func Schema(cfg store.M, scope *tmpl.Scope, limit int) (store.M, error) {
	d, err := OpenDB(cfg, scope)
	if err != nil {
		return nil, err
	}
	defer d.close()
	ctx := context.Background()
	out := store.M{}
	if d.kind == "sqlite" {
		rows, err := d.conn.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
		if err != nil {
			return nil, err
		}
		var tables []string
		for rows.Next() {
			var t string
			rows.Scan(&t)
			tables = append(tables, t)
		}
		rows.Close()
		for i, t := range tables {
			if i >= limit {
				break
			}
			cols := []any{}
			r, err := d.conn.QueryContext(ctx, "SELECT name FROM pragma_table_info(?)", t)
			if err == nil {
				for r.Next() {
					var c string
					r.Scan(&c)
					cols = append(cols, c)
				}
				r.Close()
			}
			out[t] = cols
		}
		return out, nil
	}
	rows, err := d.conn.QueryContext(ctx, "SELECT TABLE_SCHEMA, TABLE_NAME, COLUMN_NAME FROM INFORMATION_SCHEMA.COLUMNS "+
		"ORDER BY TABLE_SCHEMA, TABLE_NAME, ORDINAL_POSITION")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var schema, table, col string
		if err := rows.Scan(&schema, &table, &col); err != nil {
			return nil, err
		}
		key := table
		if schema != "dbo" && schema != "public" {
			key = schema + "." + table
		}
		if _, ok := out[key]; !ok && len(out) >= limit {
			continue
		}
		l, _ := out[key].([]any)
		out[key] = append(l, col)
	}
	return out, nil
}

var (
	goSplit   = regexp.MustCompile(`(?im)^\s*GO\s*;?\s*$`)
	queryHead = regexp.MustCompile(`(?is)^\s*(SELECT|WITH|PRAGMA|VALUES|EXPLAIN|SHOW|TABLE)\b`)
	returning = regexp.MustCompile(`(?i)\bRETURNING\b`)
)

// splitSQLite splits a script at semicolons that are outside quotes, comments and BEGIN…END blocks.
func splitSQLite(sqlText string) []string {
	var out []string
	var b strings.Builder
	depth := 0
	word := strings.Builder{}
	flushWord := func() {
		w := strings.ToUpper(word.String())
		if w == "BEGIN" || w == "CASE" {
			depth++
		} else if w == "END" && depth > 0 {
			depth--
		}
		word.Reset()
	}
	r := []rune(sqlText)
	for i := 0; i < len(r); i++ {
		ch := r[i]
		switch {
		case ch == '\'' || ch == '"' || ch == '`' || ch == '[':
			flushWord()
			end := ch
			if ch == '[' {
				end = ']'
			}
			b.WriteRune(ch)
			for i++; i < len(r); i++ {
				b.WriteRune(r[i])
				if r[i] == end {
					break
				}
			}
			continue
		case ch == '-' && i+1 < len(r) && r[i+1] == '-':
			flushWord()
			for ; i < len(r) && r[i] != '\n'; i++ {
				b.WriteRune(r[i])
			}
			if i < len(r) {
				b.WriteRune('\n')
			}
			continue
		case ch == '/' && i+1 < len(r) && r[i+1] == '*':
			flushWord()
			for ; i < len(r); i++ {
				b.WriteRune(r[i])
				if r[i] == '/' && i > 0 && r[i-1] == '*' && b.Len() > 2 {
					break
				}
			}
			continue
		case ch == ';':
			flushWord()
			if depth == 0 {
				if s := strings.TrimSpace(b.String()); s != "" {
					out = append(out, s)
				}
				b.Reset()
				continue
			}
		case (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_':
			word.WriteRune(ch)
		default:
			flushWord()
		}
		b.WriteRune(ch)
	}
	flushWord()
	if s := strings.TrimSpace(b.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func splitBatches(text, kind string) []string {
	switch kind {
	case "mssql":
		var out []string
		for _, p := range goSplit.Split(text, -1) {
			if strings.TrimSpace(p) != "" {
				out = append(out, p)
			}
		}
		return out
	case "sqlite":
		return splitSQLite(text)
	}
	return []string{text}
}

type resultSet struct {
	Columns []string
	Rows    []store.M
}

func convertValue(v any, typeName string) any {
	t := strings.ToUpper(typeName)
	switch x := v.(type) {
	case []byte:
		switch {
		case t == "UNIQUEIDENTIFIER" && len(x) == 16:
			b := []byte{x[3], x[2], x[1], x[0], x[5], x[4], x[7], x[6]}
			b = append(b, x[8:]...)
			h := hex.EncodeToString(b)
			return strings.ToUpper(h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:])
		case strings.Contains(t, "BINARY") || strings.Contains(t, "IMAGE") || strings.Contains(t, "BLOB") ||
			strings.Contains(t, "BYTEA") || t == "TIMESTAMP" || t == "ROWVERSION":
			return "0x" + hex.EncodeToString(x)
		}
		return string(x)
	case time.Time:
		if t == "DATE" {
			return x.Format("2006-01-02")
		}
		return x.Format("2006-01-02T15:04:05.999999")
	case int64, float64, bool, string, nil:
		return x
	case int32:
		return int64(x)
	case float32:
		return float64(x)
	}
	return fmt.Sprint(v)
}

func readRows(rows *sql.Rows, limit int) (resultSet, error) {
	cols, err := rows.Columns()
	if err != nil {
		return resultSet{}, err
	}
	types, _ := rows.ColumnTypes()
	rs := resultSet{Columns: cols, Rows: []store.M{}}
	for rows.Next() {
		if len(rs.Rows) >= limit {
			continue
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return rs, err
		}
		row := store.M{}
		for i, c := range cols {
			tn := ""
			if i < len(types) {
				tn = types[i].DatabaseTypeName()
			}
			row[c] = convertValue(vals[i], tn)
		}
		rs.Rows = append(rs.Rows, row)
	}
	return rs, rows.Err()
}

func (c *Ctx) dbConn(name string) (*dbConn, error) {
	if d, ok := c.dbs[name]; ok {
		return d, nil
	}
	for _, d := range store.Objs(c.Env, "databases") {
		if store.Str(d, "name") == name {
			conn, err := OpenDB(d, c.Scope)
			if err != nil {
				return nil, err
			}
			c.dbs[name] = conn
			return conn, nil
		}
	}
	return nil, fmt.Errorf("Database connection '%s' is not defined in environment '%s'", name, store.Str(c.Env, "name"))
}

func (c *Ctx) runDB(cfg store.M) (_ *outcome, retErr error) {
	d, err := c.dbConn(store.Str(cfg, "connection"))
	if err != nil {
		return nil, err
	}
	text, err := c.Scope.RenderStr(store.Str(cfg, "sql"))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("SQL is empty")
	}
	useTx := cfg["transaction"] != false
	var q queryer = d.conn
	if useTx {
		if err := d.begin(c.ctx); err != nil {
			return nil, err
		}
		q = d.tx
		// With Database changes = commit, each step's transaction ends with the step: a failed step rolls back
		// its own changes, so a later step (with or without a transaction) does not find it still open.
		if store.Str(c.Settings, "dbMode") != "rollback" {
			defer func() {
				if retErr != nil && d.tx != nil {
					_ = d.rollback()
				}
			}()
		}
	} else if d.tx != nil {
		return nil, fmt.Errorf("This step runs without a transaction, but changes from earlier steps on '%s' are still in an open transaction "+
			"(Database changes = roll back at the end). Set Database changes to commit, or run this step inside the transaction", store.Str(cfg, "connection"))
	}
	var sets []resultSet
	var messages []any
	affected := int64(-1)
	addAffected := func(n int64) {
		if affected < 0 {
			affected = 0
		}
		affected += n
	}
	started := time.Now()
	for _, batch := range splitBatches(text, d.kind) {
		switch d.kind {
		case "mssql":
			retmsg := &sqlexp.ReturnMessage{}
			rows, err := q.QueryContext(c.ctx, batch, retmsg)
			if err != nil {
				return nil, err
			}
			sawRows := false
			active := true
			var runErr error
			for active {
				switch m := retmsg.Message(c.ctx).(type) {
				case sqlexp.MsgNotice:
					messages = append(messages, m.Message.String())
				case sqlexp.MsgNext:
					rs, err := readRows(rows, 1000)
					if err != nil {
						runErr = err
						active = false
						break
					}
					if len(rs.Columns) > 0 {
						sets = append(sets, rs)
						sawRows = true
					}
				case sqlexp.MsgRowsAffected:
					if !sawRows {
						addAffected(m.Count)
					}
				case sqlexp.MsgNextResultSet:
					sawRows = false
					active = rows.NextResultSet()
				case sqlexp.MsgError:
					runErr = m.Error
				case nil:
					active = false
				}
				if c.ctx.Err() != nil {
					active = false
				}
			}
			rows.Close()
			if runErr != nil {
				return nil, runErr
			}
		default:
			if queryHead.MatchString(batch) || returning.MatchString(batch) {
				rows, err := q.QueryContext(c.ctx, batch)
				if err != nil {
					return nil, err
				}
				rs, err := readRows(rows, 1000)
				rows.Close()
				if err != nil {
					return nil, err
				}
				sets = append(sets, rs)
			} else {
				res, err := q.ExecContext(c.ctx, batch)
				if err != nil {
					return nil, err
				}
				if n, err := res.RowsAffected(); err == nil && n >= 0 {
					addAffected(n)
				}
			}
		}
	}
	if useTx && store.Str(c.Settings, "dbMode") != "rollback" {
		if err := d.commit(); err != nil {
			return nil, err
		}
	}
	ms := time.Since(started).Milliseconds()
	last := resultSet{Columns: []string{}, Rows: []store.M{}}
	if len(sets) > 0 {
		last = sets[len(sets)-1]
	}
	rowsAny := make([]any, len(last.Rows))
	for i, r := range last.Rows {
		rowsAny[i] = r
	}
	setsAny := []any{}
	from := 0
	if len(sets) > 5 {
		from = len(sets) - 5
	}
	for _, s := range sets[from:] {
		rows := make([]any, len(s.Rows))
		for i, r := range s.Rows {
			rows[i] = r
		}
		cols := make([]any, len(s.Columns))
		for i, x := range s.Columns {
			cols[i] = x
		}
		setsAny = append(setsAny, store.M{"columns": cols, "rows": rows})
	}
	view := store.M{}
	if len(last.Rows) > 0 {
		for k, v := range last.Rows[0] {
			view[k] = v
		}
	}
	view["rows"] = rowsAny
	view["rowCount"] = float64(len(rowsAny))
	view["affected"] = float64(affected)
	view["resultSets"] = setsAny
	resolve := func(source, path string) (any, bool) {
		switch source {
		case "rowCount":
			return float64(len(rowsAny)), true
		case "affected":
			return float64(affected), true
		}
		return check.Pick(view, path)
	}
	detail := store.M{"sql": text, "timeMs": ms, "affected": affected, "resultSets": setsAny}
	if len(messages) > 0 {
		detail["messages"] = messages
	}
	return &outcome{resolve: resolve, detail: detail}, nil
}
