package inbox

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	netmail "net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // e-mails em ISO-8859-1, Windows-1252...
	"github.com/emersion/go-message/mail"
	"github.com/jackc/pgx/v5"

	"github.com/RicoGama/ceasa-fruit/api/internal/config"
	"github.com/RicoGama/ceasa-fruit/api/internal/db"
	"github.com/RicoGama/ceasa-fruit/api/internal/postgres"
)

// Limites do que entra de cada e-mail.
const (
	maxBodyChars       = 100_000
	maxAttachmentBytes = 15 << 20 // por anexo
	maxMessageBytes    = 40 << 20 // e-mail inteiro: acima disso, só o cabeçalho
	minInlineImage     = 15 << 10 // imagem no corpo menor que isso é logo de assinatura
	maxAttachments     = 20
)

// MailPoller lê a caixa pedidos@ por IMAP e cria um pedido para cada e-mail
// novo. Só lê (a caixa fica como está: os e-mails continuam lá, não lidos).
// O mesmo e-mail nunca entra duas vezes: o Message-ID é único no banco, e a
// posição (último UID lido) só avança depois de gravar.
type MailPoller struct {
	DB     postgres.DB
	Config config.OrdersMail
	Logger *slog.Logger
	// Now: trocado nos testes.
	Now func() time.Time

	mu sync.Mutex // uma leitura por vez (o ciclo e o "verificar agora")
}

// Configured diz se há caixa para ler.
func (p *MailPoller) Configured() bool { return p != nil && p.Config.Host != "" }

// Run olha a caixa a cada PollInterval até o ctx acabar.
func (p *MailPoller) Run(ctx context.Context) {
	interval := p.Config.PollInterval
	if interval < 10*time.Second {
		interval = time.Minute
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if _, err := p.Poll(ctx); err != nil && ctx.Err() == nil {
			p.Logger.Warn("orders mailbox", "error", err)
		}
		timer.Reset(interval)
	}
}

// Poll lê os e-mails novos agora. Devolve quantos pedidos criou.
func (p *MailPoller) Poll(ctx context.Context) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	imported, err := p.poll(ctx)
	var msg *string
	if err != nil {
		m := friendlyMailError(err)
		msg = &m
	}
	if serr := p.DB.InTx(ctx, func(tx postgres.Tx) error {
		return tx.SetInboxMailChecked(ctx, db.SetInboxMailCheckedParams{Error: msg, Imported: int32(imported)})
	}); serr != nil && err == nil {
		err = serr
	}
	return imported, err
}

func (p *MailPoller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *MailPoller) poll(ctx context.Context) (int, error) {
	c, err := p.dial()
	if err != nil {
		return 0, err
	}
	defer func() { _ = c.Logout() }()
	c.Timeout = 2 * time.Minute

	user := p.Config.Username
	if user == "" {
		user = p.Config.Address
	}
	if err := c.Login(user, p.Config.Password); err != nil {
		return 0, fmt.Errorf("login: %w", err)
	}
	mailbox := p.Config.Mailbox
	if mailbox == "" {
		mailbox = "INBOX"
	}
	mbox, err := c.Select(mailbox, true) // só leitura: não marca como lido
	if err != nil {
		return 0, fmt.Errorf("select %s: %w", mailbox, err)
	}

	var state db.InboxMailState
	if err := p.DB.InTx(ctx, func(tx postgres.Tx) error {
		state, err = tx.GetInboxMailState(ctx)
		return err
	}); err != nil {
		return 0, err
	}

	// Primeira leitura, outra pasta, ou o servidor renumerou a caixa
	// (UIDVALIDITY mudou): recomeça pelos e-mails dos últimos dias. Os que
	// já entraram não se repetem (Message-ID).
	criteria := imap.NewSearchCriteria()
	fresh := state.UidValidity == nil || *state.UidValidity != int64(mbox.UidValidity) ||
		state.Mailbox == nil || *state.Mailbox != mailbox
	lastUID := uint32(state.LastUid)
	if fresh {
		lastUID = 0
		days := p.Config.SinceDays
		if days < 0 {
			days = 0
		}
		criteria.Since = p.now().AddDate(0, 0, -days)
	} else {
		set := new(imap.SeqSet)
		set.AddRange(lastUID+1, 0) // lastUID+1:*
		criteria.Uid = set
	}
	uids, err := c.UidSearch(criteria)
	if err != nil {
		return 0, fmt.Errorf("search: %w", err)
	}
	// "N:*" sempre traz o último, mesmo já lido: fica só com os novos.
	news := uids[:0]
	for _, u := range uids {
		if u > lastUID {
			news = append(news, u)
		}
	}
	slices.Sort(news)

	imported := 0
	position := lastUID
	for _, uid := range news {
		if ctx.Err() != nil {
			break
		}
		created, err := p.importOne(ctx, c, mbox.UidValidity, uid)
		if err != nil {
			// Para aqui: a posição fica no último gravado e tenta de novo no próximo ciclo.
			_ = p.savePosition(ctx, mailbox, mbox.UidValidity, position)
			return imported, err
		}
		if created {
			imported++
		}
		position = uid
	}
	if fresh || position != lastUID {
		if err := p.savePosition(ctx, mailbox, mbox.UidValidity, position); err != nil {
			return imported, err
		}
	}
	return imported, nil
}

func (p *MailPoller) savePosition(ctx context.Context, mailbox string, validity, uid uint32) error {
	return p.DB.InTx(ctx, func(tx postgres.Tx) error {
		return tx.SetInboxMailPosition(ctx, db.SetInboxMailPositionParams{
			Mailbox: &mailbox, UidValidity: ptr(int64(validity)), LastUid: int64(uid),
		})
	})
}

func (p *MailPoller) dial() (*client.Client, error) {
	addr := net.JoinHostPort(p.Config.Host, strconv.Itoa(p.Config.Port))
	dialer := &net.Dialer{Timeout: 30 * time.Second}
	tlsCfg := &tls.Config{ServerName: p.Config.Host, MinVersion: tls.VersionTLS12}
	switch p.Config.TLS {
	case "none":
		return client.DialWithDialer(dialer, addr)
	case "starttls":
		c, err := client.DialWithDialer(dialer, addr)
		if err != nil {
			return nil, err
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			_ = c.Logout()
			return nil, err
		}
		return c, nil
	default:
		return client.DialWithDialerTLS(dialer, addr, tlsCfg)
	}
}

// importOne busca um e-mail e grava o pedido. false = já existia.
func (p *MailPoller) importOne(ctx context.Context, c *client.Client, validity, uid uint32) (bool, error) {
	set := new(imap.SeqSet)
	set.AddNum(uid)

	// Primeiro o tamanho: e-mail enorme entra só com o cabeçalho.
	size, internal, err := fetchMeta(c, set)
	if err != nil {
		return false, err
	}
	section := &imap.BodySectionName{Peek: true}
	tooBig := size > maxMessageBytes
	if tooBig {
		section.Specifier = imap.HeaderSpecifier
	}
	raw, err := fetchBody(c, set, section)
	if err != nil {
		return false, err
	}

	parsed, err := Parse(bytes.NewReader(raw))
	if err != nil {
		return false, fmt.Errorf("e-mail UID %d: %w", uid, err)
	}
	if tooBig {
		parsed.Body = fmt.Sprintf("(E-mail de %d MB: grande demais para trazer. Abra na caixa %s.)",
			size>>20, p.Config.Address)
		parsed.Attachments = nil
	}
	if parsed.MessageID == "" {
		parsed.MessageID = fmt.Sprintf("<uid-%d-%d@%s>", validity, uid, p.Config.Host)
	}
	received := internal
	if received.IsZero() {
		received = parsed.Date
	}
	if received.IsZero() {
		received = p.now()
	}

	created := false
	err = p.DB.InTx(ctx, func(tx postgres.Tx) error {
		created, err = SaveEmail(ctx, tx, parsed, received)
		return err
	})
	return created, err
}

func fetchMeta(c *client.Client, set *imap.SeqSet) (uint32, time.Time, error) {
	ch := make(chan *imap.Message, 1)
	done := make(chan error, 1)
	go func() { done <- c.UidFetch(set, []imap.FetchItem{imap.FetchRFC822Size, imap.FetchInternalDate}, ch) }()
	var size uint32
	var date time.Time
	for m := range ch {
		size, date = m.Size, m.InternalDate
	}
	return size, date, <-done
}

func fetchBody(c *client.Client, set *imap.SeqSet, section *imap.BodySectionName) ([]byte, error) {
	ch := make(chan *imap.Message, 1)
	done := make(chan error, 1)
	go func() { done <- c.UidFetch(set, []imap.FetchItem{section.FetchItem()}, ch) }()
	var raw []byte
	for m := range ch {
		if r := m.GetBody(section); r != nil {
			b, err := io.ReadAll(r)
			if err != nil {
				for range ch {
				}
				<-done
				return nil, err
			}
			raw = b
		}
	}
	if err := <-done; err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, errors.New("empty message")
	}
	return raw, nil
}

// SaveEmail grava o e-mail como pedido: acha o cliente pelo remetente (ou
// pelo remetente original, se alguém da empresa encaminhou). false = este
// e-mail já tinha entrado.
func SaveEmail(ctx context.Context, tx postgres.Tx, m *Email, received time.Time) (bool, error) {
	sender := m.From
	var forwardedBy *string
	if sender.Address != "" {
		staff, err := tx.IsStaffEmail(ctx, sender.Address)
		if err != nil {
			return false, err
		}
		if staff {
			fb := sender.Address
			if sender.Name != "" {
				fb = sender.Name + " <" + sender.Address + ">"
			}
			forwardedBy = &fb
			if orig, ok := OriginalSender(m.Body); ok {
				sender = orig
			}
		}
	}

	var customerID *int64
	if sender.Address != "" {
		ids, err := tx.FindCustomersByEmail(ctx, sender.Address)
		if err != nil {
			return false, err
		}
		if len(ids) == 1 { // dois clientes com o mesmo e-mail: deixa a pessoa escolher
			customerID = &ids[0]
		}
	}

	id, err := tx.CreateInboxOrder(ctx, db.CreateInboxOrderParams{
		Source: SourceEmail, CustomerID: customerID,
		SenderName: nonEmpty(sender.Name), SenderEmail: nonEmpty(strings.ToLower(sender.Address)),
		ForwardedBy: forwardedBy, Subject: nonEmpty(m.Subject), Body: nonEmpty(m.Body),
		MessageID: &m.MessageID, ReceivedAt: received,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // ON CONFLICT: já entrou
	}
	if err != nil {
		return false, err
	}
	for _, a := range m.Attachments {
		if _, err := tx.AddInboxAttachment(ctx, db.AddInboxAttachmentParams{
			OrderID: id, Filename: a.Filename, ContentType: a.ContentType, SizeBytes: int32(len(a.Data)), Data: a.Data,
		}); err != nil {
			return false, err
		}
	}
	note := "E-mail"
	if sender.Address != "" {
		note = "E-mail de " + sender.Address
	}
	if forwardedBy != nil {
		note += ", encaminhado por " + *forwardedBy
	}
	if m.Skipped > 0 {
		note += fmt.Sprintf(" (%d anexo(s) grande(s) demais ficaram só na caixa de e-mail)", m.Skipped)
	}
	return true, tx.AddInboxEvent(ctx, db.AddInboxEventParams{OrderID: id, Kind: EventReceived, Note: &note})
}

// ---------------------------------------------------------------------------
// Leitura do e-mail (MIME)
// ---------------------------------------------------------------------------

// Email: o que interessa de um e-mail.
type Email struct {
	MessageID   string
	From        Address
	Subject     string
	Date        time.Time
	Body        string // texto; se só tinha HTML, o HTML sem as marcações
	Attachments []File
	Skipped     int // anexos acima do limite
}

// Address: nome e e-mail.
type Address struct{ Name, Address string }

// File: um anexo.
type File struct {
	Filename    string
	ContentType string
	Data        []byte
}

// Parse lê um e-mail (RFC 5322 / MIME).
func Parse(r io.Reader) (*Email, error) {
	mr, err := mail.CreateReader(r)
	if err != nil && !message.IsUnknownCharset(err) && !message.IsUnknownEncoding(err) {
		return nil, err
	}
	out := &Email{}
	h := mr.Header
	if id, err := h.MessageID(); err == nil && id != "" {
		out.MessageID = "<" + id + ">"
	}
	if from, err := h.AddressList("From"); err == nil && len(from) > 0 {
		out.From = Address{Name: strings.TrimSpace(from[0].Name), Address: strings.ToLower(from[0].Address)}
	} else if raw := h.Get("From"); raw != "" {
		out.From = parseLooseAddress(raw)
	}
	if s, err := h.Subject(); err == nil {
		out.Subject = strings.TrimSpace(s)
	} else {
		out.Subject = strings.TrimSpace(h.Get("Subject"))
	}
	if d, err := h.Date(); err == nil {
		out.Date = d
	}

	var plain, htmlBody string
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if message.IsUnknownCharset(err) || message.IsUnknownEncoding(err) {
				continue
			}
			// Corpo só com cabeçalho (e-mail grande demais) ou MIME quebrado:
			// fica com o que já leu.
			break
		}
		switch ph := part.Header.(type) {
		case *mail.InlineHeader:
			ct, params, _ := ph.ContentType()
			name := params["name"]
			if _, dp, err := ph.ContentDisposition(); err == nil && dp["filename"] != "" {
				name = dp["filename"]
			}
			switch {
			case ct == "text/plain" && name == "" && plain == "":
				b, _ := io.ReadAll(io.LimitReader(part.Body, maxBodyChars*4))
				plain = string(b)
			case ct == "text/html" && name == "" && htmlBody == "":
				b, _ := io.ReadAll(io.LimitReader(part.Body, maxBodyChars*8))
				htmlBody = string(b)
			case strings.HasPrefix(ct, "image/"):
				// Imagem no corpo: foto colada guarda; logo de assinatura não.
				out.addFile(name, ct, part.Body, minInlineImage)
			}
		case *mail.AttachmentHeader:
			name, _ := ph.Filename()
			ct, _, _ := ph.ContentType()
			out.addFile(name, ct, part.Body, 0)
		}
	}
	body := plain
	if strings.TrimSpace(body) == "" && htmlBody != "" {
		body = HTMLToText(htmlBody)
	}
	out.Body = truncate(strings.TrimSpace(normalizeNewlines(body)), maxBodyChars)
	return out, nil
}

func (e *Email) addFile(name, ct string, r io.Reader, minSize int) {
	if len(e.Attachments) >= maxAttachments {
		e.Skipped++
		return
	}
	data, err := io.ReadAll(io.LimitReader(r, maxAttachmentBytes+1))
	if err != nil {
		return
	}
	if len(data) > maxAttachmentBytes {
		e.Skipped++
		return
	}
	if len(data) < minSize {
		return
	}
	if ct == "" {
		ct = "application/octet-stream"
	}
	if name == "" {
		name = "anexo" + extensionFor(ct)
	}
	e.Attachments = append(e.Attachments, File{Filename: cleanFilename(name), ContentType: ct, Data: data})
}

// OriginalSender acha o remetente original num e-mail encaminhado (as linhas
// "De:" / "From:" que o Gmail e o Outlook colocam no corpo).
func OriginalSender(body string) (Address, bool) {
	for _, m := range fromLine.FindAllStringSubmatch(body, -1) {
		if a := parseLooseAddress(m[1]); a.Address != "" {
			return a, true
		}
	}
	return Address{}, false
}

var (
	fromLine  = regexp.MustCompile(`(?im)^[>\s*]*(?:de|from)\s*:\s*\**\s*(.+)$`)
	emailRe   = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)+`)
	tagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
	dropRe    = regexp.MustCompile(`(?is)<(style|script|head)[^>]*>.*?</(style|script|head)>`)
	breakRe   = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/tr|/li|/h[1-6]|/table)\s*/?>`)
	cellRe    = regexp.MustCompile(`(?i)</t[dh]\s*>`)
	blankRe   = regexp.MustCompile(`\n{3,}`)
	spacesRe  = regexp.MustCompile(`[ \t\x{00A0}]+`)
	filenameR = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]+`)
)

func parseLooseAddress(s string) Address {
	s = strings.TrimSpace(s)
	if a, err := netmail.ParseAddress(s); err == nil {
		return Address{Name: strings.TrimSpace(a.Name), Address: strings.ToLower(a.Address)}
	}
	addr := emailRe.FindString(s)
	if addr == "" {
		return Address{}
	}
	name := s
	if i := strings.IndexAny(s, "<["); i >= 0 {
		name = s[:i]
	} else {
		name = strings.Replace(s, addr, "", 1)
	}
	name = strings.Trim(strings.TrimSpace(name), `"'*`)
	return Address{Name: name, Address: strings.ToLower(addr)}
}

// HTMLToText tira as marcações do HTML, mantendo as quebras de linha.
func HTMLToText(s string) string {
	s = dropRe.ReplaceAllString(s, "")
	s = breakRe.ReplaceAllString(s, "\n")
	s = cellRe.ReplaceAllString(s, "\t")
	s = tagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(normalizeNewlines(s), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(spacesRe.ReplaceAllString(l, " "))
	}
	return strings.TrimSpace(blankRe.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

func normalizeNewlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "\n…"
}

func cleanFilename(s string) string {
	s = strings.TrimSpace(filenameR.ReplaceAllString(s, "_"))
	if s == "" {
		return "anexo"
	}
	if len(s) > 200 {
		s = s[len(s)-200:]
	}
	return s
}

func extensionFor(ct string) string {
	switch ct {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "application/pdf":
		return ".pdf"
	}
	return ""
}

// friendlyMailError: a mensagem que aparece na tela quando a leitura falha.
func friendlyMailError(err error) string {
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "login") && (strings.Contains(low, "auth") || strings.Contains(low, "invalid") ||
		strings.Contains(low, "credential") || strings.Contains(low, "password") || strings.Contains(low, "bad username")):
		return "Usuário ou senha do e-mail recusados (" + msg + ")"
	case strings.Contains(low, "no such host") || strings.Contains(low, "timeout") || strings.Contains(low, "refused") ||
		strings.Contains(low, "unreachable"):
		return "Não foi possível conectar ao servidor de e-mail (" + msg + ")"
	}
	return msg
}

func nonEmpty(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func ptr[T any](v T) *T { return &v }
