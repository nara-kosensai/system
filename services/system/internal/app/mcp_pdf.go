package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/web"
	accountingapp "github.com/fumikun/hr/services/system/internal/accounting/app"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
	filesdomain "github.com/fumikun/hr/services/system/internal/files/domain"
	mcppg "github.com/fumikun/hr/services/system/internal/mcp/adapter/out/pg"
	mcpapp "github.com/fumikun/hr/services/system/internal/mcp/app"
)

// MCPPDF は、AI アプリから領収書の PDF を付ける二つの道（SPEC-24）。
//   - 一度だけ使える送り先（Gemini CLI・Claude Code など、ターミナルから curl で送れるアプリ）
//   - ChatGPT のファイル渡し（download_url を、許可したホストだけから取る）
//
// どちらも、画面から付けるときと同じ検査（中身が PDF か・大きさ・付属情報）と、同じ領収書の規則（登録した本人・下書きだけ）を通る。
type MCPPDF struct {
	Acc     *accountingapp.Service
	Files   *filesapp.Service
	Store   *mcppg.UploadStore
	People  mcpapp.People
	Now     func() time.Time
	Hosts   []string // ChatGPT の取得先に許すホスト（MCP_FILE_HOSTS）。空なら受け取らない
	Origin  string
	Log     *slog.Logger
	Client  *http.Client
	Pending time.Duration // 送り先の有効時間（10 分）
}

// MCP の PDF の道の、外に返す誤り。
var (
	ErrMCPPDFNotPDF     = errors.New("mcp: not a pdf")
	ErrMCPPDFTooLarge   = errors.New("mcp: pdf too large")
	ErrMCPPDFNotDraft   = errors.New("mcp: receipt is not a draft")
	ErrMCPPDFNotOwner   = errors.New("mcp: receipt is not registered by this person")
	ErrMCPFileHostsOff  = errors.New("mcp: file download is not allowed on this server")
	ErrMCPFileURL       = errors.New("mcp: file url is not allowed")
	ErrMCPFileBlocked   = errors.New("mcp: file host address is not allowed")
	ErrMCPUploadForbid  = errors.New("mcp: upload link person is not allowed")
	mcpUploadTTL        = 10 * time.Minute
	mcpFileFetchTimeout = 30 * time.Second
)

// NewMCPPDF は既定の値で組み立てる（テストと Provider から使う）。
func NewMCPPDF(acc *accountingapp.Service, files *filesapp.Service, st *mcppg.UploadStore, people mcpapp.People,
	now func() time.Time, hosts []string, origin string, log *slog.Logger) *MCPPDF {
	m := &MCPPDF{Acc: acc, Files: files, Store: st, People: people, Now: now, Hosts: hosts, Origin: origin, Log: log, Pending: mcpUploadTTL}
	m.Client = &http.Client{Timeout: mcpFileFetchTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("mcp: redirects are not followed for file download")
	}, Transport: &http.Transport{DialContext: safeDial, TLSHandshakeTimeout: 10 * time.Second}}
	return m
}

// actorCtx は、この人の操作として DB を読み書きするための ctx（RLS の主体）。MCP の道具の中と同じ決まり。
func actorCtx(ctx context.Context, p *principal.Principal) context.Context {
	return tx.WithActor(ctx, tx.Actor{PersonID: p.PersonID, IsAdmin: p.IsAdmin})
}

// receiptOwned は、この人が登録した下書きの領収書かを確かめる（画面の規則と同じ：登録した本人が、下書きを直す）。
func (m *MCPPDF) receiptOwned(ctx context.Context, p *principal.Principal, fy, id uuid.UUID) (accountingapp.Receipt, error) {
	ctx = actorCtx(ctx, p)
	a := accountingapp.Actor{PersonID: p.PersonID, IsAdmin: p.IsAdmin}
	r, err := m.Acc.Receipt(ctx, a, fy, id)
	if err != nil {
		return r, err
	}
	if r.CreatedBy != p.PersonID {
		return r, ErrMCPPDFNotOwner
	}
	if r.Status != "draft" {
		return r, ErrMCPPDFNotDraft
	}
	return r, nil
}

// Attach は PDF を領収書に付ける。検査は files の Upload（画面と同じ）、領収書の規則は UpdateReceipt（画面と同じ）。
func (m *MCPPDF) Attach(ctx context.Context, p *principal.Principal, fy, id uuid.UUID, name string, data []byte) (uuid.UUID, error) {
	ctx = actorCtx(ctx, p)
	r, err := m.receiptOwned(ctx, p, fy, id)
	if err != nil {
		return uuid.Nil, err
	}
	f, err := m.Files.Upload(ctx, p.PersonID, name, data)
	if err != nil {
		return uuid.Nil, err
	}
	if f.Kind != "pdf" {
		return uuid.Nil, ErrMCPPDFNotPDF
	}
	r.FileID = f.ID
	if _, err := m.Acc.UpdateReceipt(ctx, accountingapp.Actor{PersonID: p.PersonID, IsAdmin: p.IsAdmin}, fy, id, r); err != nil {
		return uuid.Nil, err
	}
	return f.ID, nil
}

// Issue は、一度だけ使える送り先を発行する。値は返すだけで、保存しない（SHA-256 だけを入れる）。
func (m *MCPPDF) Issue(ctx context.Context, p *principal.Principal, fy, id uuid.UUID) (string, time.Time, error) {
	ctx = actorCtx(ctx, p)
	if _, err := m.receiptOwned(ctx, p, fy, id); err != nil {
		return "", time.Time{}, err
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	value := base64.RawURLEncoding.EncodeToString(raw[:])
	sum := sha256.Sum256([]byte(value))
	now := m.Now()
	exp := now.Add(m.Pending)
	if err := m.Store.Insert(ctx, sum[:], mcppg.UploadToken{PersonID: p.PersonID, FiscalYearID: fy, ReceiptID: id}, now, exp); err != nil {
		return "", time.Time{}, err
	}
	return value, exp, nil
}

// Upload は、送り先の値に届いた PDF を、その下書きに付ける（一度だけ。使ったら、中身が悪くても使い終わる）。
func (m *MCPPDF) Upload(ctx context.Context, value string, data []byte) (uuid.UUID, error) {
	if len(data) == 0 || len(data) > filesdomain.MaxSize {
		return uuid.Nil, ErrMCPPDFTooLarge
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return uuid.Nil, ErrMCPPDFNotPDF
	}
	sum := sha256.Sum256([]byte(value))
	now := m.Now()
	t, err := m.Store.Consume(ctx, sum[:], now)
	if err != nil {
		return uuid.Nil, err
	}
	p, err := m.People.Usable(ctx, t.PersonID, now)
	if err != nil {
		return uuid.Nil, ErrMCPUploadForbid
	}
	return m.Attach(ctx, p, t.FiscalYearID, t.ReceiptID, "receipt.pdf", data)
}

// checkFileURL は、ChatGPT が渡した download_url を、許すものだけに絞る（https・ユーザー名なし・既定の口・許したホスト）。
func checkFileURL(raw string, hosts []string) (*url.URL, error) {
	if len(hosts) == 0 {
		return nil, ErrMCPFileHostsOff
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Port() != "" {
		return nil, ErrMCPFileURL
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" && (host == h || strings.HasSuffix(host, "."+h)) {
			return u, nil
		}
	}
	return nil, ErrMCPFileURL
}

// refusedHost は、拒んだ取得先のホスト名だけを返す（URL の残りやクエリは返さない）。読めなければ空。
func refusedHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// publicIP は、外へ出てよい宛先か（内部・予約・リンクローカル・共有の網などは拒む）。
func publicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		switch {
		case v4[0] == 0: // 0.0.0.0/8
			return false
		case v4[0] == 100 && v4[1]&0xc0 == 64: // 100.64.0.0/10（共有の網）
			return false
		case v4[0] == 198 && (v4[1]&0xfe) == 18: // 198.18.0.0/15（試験用）
			return false
		case v4[0] >= 240: // 240.0.0.0/4 と放送
			return false
		}
	}
	return true
}

// safeDial は、名前を解決したあとの接続先を確かめてから繋ぐ（名前だけ見て、内部へ飛ばされるのを防ぐ）。
func safeDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, ErrMCPFileBlocked
	}
	for _, ip := range ips {
		if !publicIP(ip.IP) {
			return nil, ErrMCPFileBlocked
		}
	}
	d := &net.Dialer{Timeout: 10 * time.Second}
	return d.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
}

// Fetch は ChatGPT の download_url から PDF を取る（許したホストだけ、内部の宛先は拒み、大きさと時間に上限）。
func (m *MCPPDF) Fetch(ctx context.Context, raw string) ([]byte, error) {
	u, err := checkFileURL(raw, m.Hosts)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrMCPFileURL
	}
	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, ErrMCPFileBlocked
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("mcp: file download status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, filesdomain.MaxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > filesdomain.MaxSize {
		return nil, ErrMCPPDFTooLarge
	}
	return data, nil
}

// mcpPDFAudit は PDF を付けた・送り先を発行したことを、操作の履歴に残す（値は残さない）。
func (h *MCPHTTP) mcpPDFAudit(ctx context.Context, outer *http.Request, p *principal.Principal, action string, receipt uuid.UUID, result string) error {
	return h.Audit.Record(ctx, auditport.Event{ActorPersonID: p.PersonID, ActorSessionID: p.SessionID, Action: action,
		ResourceKind: "receipt", ResourceID: receipt.String(), Result: result, RequestID: httpx.RequestID(ctx),
		IP: web.ClientIP(outer, h.Cfg.TrustProxy)})
}

// addPDFTools は、PDF を付ける二つの道具を足す（書き込みなので、履歴を残す）。
func (h *MCPHTTP) addPDFTools(srv *mcp.Server) {
	if h.PDF == nil {
		return
	}
	srv.AddTool(&mcp.Tool{Name: "kos_issue_receipt_upload_link", Annotations: &mcp.ToolAnnotations{Title: "領収書の PDF を送る先を作る",
		ReadOnlyHint: false, OpenWorldHint: boolPtr(false)},
		Description: "登録した本人の、下書きの領収書に PDF を送るための一度だけの送り先（10分有効）を作ります。返ってきた URL に、PDF をそのまま POST します（curl の例を返します）。ターミナルが使えない AI アプリは、この道具を使えません。",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"fiscalYearId": map[string]any{"type": "string", "description": "年度の id"},
			"receiptId":    map[string]any{"type": "string", "description": "下書きの領収書の id"}},
			"required": []string{"fiscalYearId", "receiptId"}}},
		h.issueUploadLink)
	fileSchema := map[string]any{"type": "object", "properties": map[string]any{
		"download_url": map[string]any{"type": "string"},
		"file_id":      map[string]any{"type": "string"},
		"mime_type":    map[string]any{"type": "string"},
		"file_name":    map[string]any{"type": "string"}},
		"required": []string{"download_url", "file_id"}, "additionalProperties": false}
	srv.AddTool(&mcp.Tool{Name: "kos_attach_receipt_pdf", Annotations: &mcp.ToolAnnotations{Title: "領収書に PDF を付ける（ファイルを渡す）",
		ReadOnlyHint: false, OpenWorldHint: boolPtr(false)},
		Meta:        mcp.Meta{"openai/fileParams": []string{"file"}},
		Description: "利用者が会話に添付した PDF を、登録した本人の下書きの領収書に付けます。PDF はサーバーが download_url から取ります（許された取得先だけ）。",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"fiscalYearId": map[string]any{"type": "string"},
			"receiptId":    map[string]any{"type": "string"},
			"file":         fileSchema},
			"required": []string{"fiscalYearId", "receiptId", "file"}}},
		h.attachFromFile)
}

func (h *MCPHTTP) issueUploadLink(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	fy, id, ok := parseFYReceipt(req)
	if !ok {
		return toolResult("年度か領収書の番号が正しくありません。", true), nil
	}
	p, outer, err := toolCaller(req)
	if err != nil {
		return toolResult("認証が確かめられませんでした。", true), nil
	}
	value, exp, err := h.PDF.Issue(ctx, p, fy, id)
	if err != nil {
		h.Log.ErrorContext(ctx, "mcp: 送り先の発行", "err", err, "request_id", httpx.RequestID(ctx))
		return toolResult(pdfToolMessage(err), true), nil
	}
	link := h.PDF.Origin + "/mcp/upload/" + value
	_ = h.mcpPDFAudit(ctx, outer, p, "mcp.issue_upload", id, "success")
	out := fmt.Sprintf("PDF を送る先（%s まで、一度だけ使えます）:\n%s\n\n"+
		"ターミナルが使えるなら、次のように送れます（PDF のパスを置き換えて実行）:\n"+
		"curl -sS -X POST -H \"Content-Type: application/pdf\" --data-binary @領収書.pdf \"%s\"\n\n"+
		"この送り先は、この下書きにだけ使えます。他の人に渡さないでください。",
		exp.Format("15:04"), link, link)
	return toolResult(out, false), nil
}

func (h *MCPHTTP) attachFromFile(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var a struct {
		File struct {
			DownloadURL string `json:"download_url"`
			FileID      string `json:"file_id"`
			MimeType    string `json:"mime_type"`
			FileName    string `json:"file_name"`
		} `json:"file"`
	}
	if err := toolArgs(req, &a); err != nil {
		return toolResult("引数が正しくありません。", true), nil
	}
	fy, id, ok := parseFYReceipt(req)
	if !ok || a.File.DownloadURL == "" {
		return toolResult("年度・領収書の番号・ファイルが正しくありません。", true), nil
	}
	p, outer, err := toolCaller(req)
	if err != nil {
		return toolResult("認証が確かめられませんでした。", true), nil
	}
	// 取得の前に、この人がこの下書きを直せるかを確かめる（ファイルを取りに行かない）
	if _, err := h.PDF.receiptOwned(ctx, p, fy, id); err != nil {
		return toolResult(pdfToolMessage(err), true), nil
	}
	// 取得先を拒むときは、ホスト名だけを記録し、AI にもホスト名を返す（管理者が MCP_FILE_HOSTS を決められるように）
	if _, err := checkFileURL(a.File.DownloadURL, h.PDF.Hosts); err != nil && (errors.Is(err, ErrMCPFileHostsOff) || errors.Is(err, ErrMCPFileURL)) {
		if host := refusedHost(a.File.DownloadURL); host != "" {
			h.Log.WarnContext(ctx, "mcp: 許可していない取得先", "host", host, "off", errors.Is(err, ErrMCPFileHostsOff), "request_id", httpx.RequestID(ctx))
			msg := "ファイルの取得先 " + host + " は許可されていません。管理者が MCP_FILE_HOSTS にこのホスト名を入れると使えます。"
			if errors.Is(err, ErrMCPFileHostsOff) {
				msg = "ファイルの取得先 " + host + " は、このサーバーでは受け取っていません（MCP_FILE_HOSTS が空）。管理者が MCP_FILE_HOSTS にこのホスト名を入れると使えます。"
			}
			return toolResult(msg, true), nil
		}
	}
	data, err := h.PDF.Fetch(ctx, a.File.DownloadURL)
	if err != nil {
		return toolResult(pdfToolMessage(err), true), nil
	}
	name := a.File.FileName
	if name == "" {
		name = "receipt.pdf"
	}
	fileID, err := h.PDF.Attach(ctx, p, fy, id, name, data)
	if err != nil {
		return toolResult(pdfToolMessage(err), true), nil
	}
	_ = h.mcpPDFAudit(ctx, outer, p, "mcp.attach_pdf", id, "success")
	return toolResult(fmt.Sprintf("PDF を付けました（ファイル番号 %s）。画面で中身を確かめてから提出してください。", fileID), false), nil
}

// parseFYReceipt は、道具の引数の年度と領収書の番号を読む。
func parseFYReceipt(req *mcp.CallToolRequest) (uuid.UUID, uuid.UUID, bool) {
	var a struct {
		FiscalYearID string `json:"fiscalYearId"`
		ReceiptID    string `json:"receiptId"`
	}
	if err := toolArgs(req, &a); err != nil {
		return uuid.Nil, uuid.Nil, false
	}
	fy, err1 := uuid.Parse(a.FiscalYearID)
	id, err2 := uuid.Parse(a.ReceiptID)
	if err1 != nil || err2 != nil {
		return uuid.Nil, uuid.Nil, false
	}
	return fy, id, true
}

// pdfToolMessage は、PDF の道の誤りを、AI アプリと利用者に分かる文にする（内部の詳細は出さない）。
func pdfToolMessage(err error) string {
	switch {
	case errors.Is(err, ErrMCPPDFNotOwner):
		return "この領収書は、あなたが登録したものではないので、PDF を付けられません。"
	case errors.Is(err, ErrMCPPDFNotDraft):
		return "この領収書は下書きではないので、PDF を付けられません（提出したあとは直せません）。"
	case errors.Is(err, ErrMCPFileHostsOff):
		return "このサーバーでは、AI アプリからのファイルの受け取りは許可されていません。管理者に確かめてください。"
	case errors.Is(err, ErrMCPFileURL):
		return "ファイルの取得先が許可されていません。"
	case errors.Is(err, ErrMCPFileBlocked):
		return "ファイルの取得先に接続できませんでした。"
	case errors.Is(err, ErrMCPPDFNotPDF):
		return "PDF ではないので、付けられません。PDF を渡してください。"
	case errors.Is(err, ErrMCPPDFTooLarge):
		return "PDF が大きすぎます（20 MB まで）。"
	case errors.Is(err, mcppg.ErrUploadUnavailable):
		return "この送り先は使えません（期限が切れたか、使い終わっています）。"
	}
	return "PDF を付けられませんでした。画面で確かめてください。"
}

// uploadPDF は、送り先への PDF の POST を受ける（ログインはなく、送り先の値で本人を決める）。
func (h *MCPHTTP) uploadPDF() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := r.PathValue("token")
		r.Body = http.MaxBytesReader(w, r.Body, filesdomain.MaxSize+1)
		data, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "PDF が大きすぎます（20 MB まで）。"})
			return
		}
		id, err := h.PDF.Upload(r.Context(), value, data)
		switch {
		case err == nil:
			writeJSON(w, http.StatusCreated, map[string]string{"fileId": id.String(), "status": "attached"})
		case errors.Is(err, ErrMCPPDFTooLarge):
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": pdfToolMessage(err)})
		case errors.Is(err, ErrMCPPDFNotPDF):
			writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": pdfToolMessage(err)})
		case errors.Is(err, mcppg.ErrUploadUnavailable):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": pdfToolMessage(err)})
		case errors.Is(err, ErrMCPUploadForbid), errors.Is(err, ErrMCPPDFNotOwner), errors.Is(err, ErrMCPPDFNotDraft):
			writeJSON(w, http.StatusForbidden, map[string]string{"error": pdfToolMessage(err)})
		default:
			h.Log.ErrorContext(r.Context(), "mcp: pdf upload", "err", err, "request_id", httpx.RequestID(r.Context()))
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "PDF を付けられませんでした。画面で確かめてください。"})
		}
	})
}
