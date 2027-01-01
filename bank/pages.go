package main

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The cards the bank knows. Anything else is refused, so nobody types a
// real card into a sandbox.
const (
	cardOK      = "4242424242424242"
	cardDecline = "4000000000000002"
	card3DS     = "4000000000003220"
	cardSlow    = "4000000000000341"
	code3DS     = "111111"
)

var pages = template.Must(template.New("").Funcs(template.FuncMap{
	"money": money,
	"time":  func(t time.Time) string { return t.Local().Format("02.01 15:04:05") },
	"short": func(s string) string {
		if len(s) > 14 {
			return s[:14] + "…"
		}
		return s
	},
}).Parse(`
{{define "head"}}<!doctype html><html lang="uk"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}} · Тестовий банк</title>
<style>
:root{color-scheme:light dark;--bg:#f3f5f4;--card:#fff;--ink:#14201b;--mute:#5d6b65;--line:#d9e0dc;--brand:#0b6b4f;--bad:#b42318;--warn:#fff4d6;--warn-ink:#5c4400}
@media(prefers-color-scheme:dark){:root{--bg:#0f1513;--card:#18211e;--ink:#e8efec;--mute:#9aa9a3;--line:#2a3733;--brand:#3ecf9e;--bad:#ff8a7a;--warn:#3a2f0b;--warn-ink:#f5dc8a}}
*{box-sizing:border-box}body{margin:0;font:16px/1.5 system-ui,sans-serif;background:var(--bg);color:var(--ink)}
main{max-width:{{if .Wide}}1040px{{else}}440px{{end}};margin:0 auto;padding:24px 16px 56px}
.logo{display:flex;align-items:center;gap:10px;font-weight:700;margin-bottom:16px}
.logo i{width:28px;height:28px;border-radius:8px;background:var(--brand);display:block}
.note{background:var(--warn);color:var(--warn-ink);border-radius:10px;padding:10px 14px;font-size:14px;margin-bottom:16px}
.card{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:20px;margin-bottom:16px}
h1{font-size:22px;margin:0 0 4px}h2{font-size:17px;margin:0 0 12px}.mute{color:var(--mute);font-size:14px}
.sum{font-size:32px;font-weight:700;margin:12px 0 4px;font-variant-numeric:tabular-nums}
label{display:block;font-size:14px;color:var(--mute);margin:14px 0 4px}
input[type=text],input[type=number]{width:100%;font:inherit;padding:11px 12px;border:1px solid var(--line);border-radius:10px;background:transparent;color:inherit}
input:focus-visible,button:focus-visible,a:focus-visible{outline:3px solid var(--brand);outline-offset:2px}
.row{display:grid;grid-template-columns:1fr 1fr;gap:12px}
button,.btn{display:inline-block;font:inherit;font-weight:600;border:0;border-radius:10px;padding:12px 18px;background:var(--brand);color:#fff;cursor:pointer;text-decoration:none;text-align:center}
@media(prefers-color-scheme:dark){button,.btn{color:#06251b}}
button.full{width:100%;margin-top:18px}
.err{color:var(--bad);font-weight:600;margin-top:12px}
table{width:100%;border-collapse:collapse;font-size:14px}th,td{text-align:left;padding:7px 8px;border-bottom:1px solid var(--line);vertical-align:top}
th{color:var(--mute);font-weight:500}.scroll{overflow-x:auto}code{font:13px ui-monospace,monospace}
.tests td:first-child{white-space:nowrap}.ok{color:var(--brand);font-weight:600}.bad{color:var(--bad);font-weight:600}
.checks label{display:flex;gap:8px;align-items:center;color:inherit;font-size:16px;margin:8px 0}
.checks input[type=number]{width:90px}
</style></head><body><main>
<div class="logo"><i></i>Тестовий банк</div>
<div class="note">Це навчальний банк. Справжні картки тут не приймаються, гроші не списуються.</div>{{end}}

{{define "pay"}}{{template "head" .}}
<div class="card"><div class="mute">{{.Inv.Description}}</div><div class="sum">{{money .Inv.Amount}}</div>
{{if eq .State "paid"}}<p class="ok">Оплачено карткою •••• {{.Inv.Card}}</p><a class="btn" href="{{.Inv.ReturnURL}}">Повернутися до магазину</a>
{{else if eq .State "refunded"}}<p>Гроші за цим рахунком повернуто.</p><a class="btn" href="{{.Inv.ReturnURL}}">Повернутися до магазину</a>
{{else if eq .State "expired"}}<p class="bad">Час на оплату вийшов.</p><a class="btn" href="{{.Inv.ReturnURL}}">Повернутися до магазину</a>
{{else if eq .State "3ds"}}
<form method="post"><h2>Підтвердження платежу</h2><p class="mute">Банк «надіслав SMS» із кодом. У тестовому банку код завжди <code>111111</code>.</p>
<input type="hidden" name="card" value="{{.Card}}"><label for="code">Код із SMS</label>
<input id="code" type="text" name="code" inputmode="numeric" autocomplete="one-time-code" autofocus required>
{{if .Error}}<div class="err" role="alert">{{.Error}}</div>{{end}}<button class="full">Підтвердити</button></form>
{{else}}
<form method="post"><label for="card">Номер картки</label>
<input id="card" type="text" name="card" inputmode="numeric" autocomplete="off" placeholder="4242 4242 4242 4242" value="{{.Card}}" autofocus required>
<div class="row"><div><label for="expiry">Діє до</label><input id="expiry" type="text" name="expiry" placeholder="12/30" autocomplete="off" value="12/30"></div>
<div><label for="cvv">CVV</label><input id="cvv" type="text" name="cvv" inputmode="numeric" placeholder="123" autocomplete="off" value="123"></div></div>
{{if .Error}}<div class="err" role="alert">{{.Error}}</div>{{end}}<button class="full">Сплатити {{money .Inv.Amount}}</button></form>
{{end}}</div>
{{if or (eq .State "open") (eq .State "3ds")}}<div class="card"><h2>Тестові картки</h2><div class="scroll"><table class="tests">
<tr><td><code>4242 4242 4242 4242</code></td><td>Оплата проходить</td></tr>
<tr><td><code>4000 0000 0000 0002</code></td><td>Відмова: недостатньо коштів</td></tr>
<tr><td><code>4000 0000 0000 3220</code></td><td>Потрібен код із SMS</td></tr>
<tr><td><code>4000 0000 0000 0341</code></td><td>Оплата проходить, але банк повідомляє магазин із запізненням 15 секунд</td></tr>
</table></div></div>{{end}}
</main></body></html>{{end}}

{{define "home"}}{{template "head" .}}
<div class="card"><h1>Пульт банку</h1><p class="mute">Тут видно все, що банк надсилає магазину, і можна навмисно зіпсувати зв’язок.</p>
<form method="post" action="/chaos" class="checks">
<label><input type="checkbox" name="twice" {{if .Chaos.Twice}}checked{{end}}> Надсилати кожне повідомлення двічі</label>
<label>Затримувати повідомлення на <input type="number" name="delay" min="0" max="120" value="{{.Chaos.Delay}}"> с</label>
<label>Губити перші <input type="number" name="drop" min="0" max="5" value="{{.Chaos.Drop}}"> спроб кожного повідомлення</label>
<button>Зберегти</button></form></div>
<div class="card"><h2>Повідомлення магазину (вебхуки)</h2><div class="scroll"><table>
<tr><th>Час</th><th>Подія</th><th>Номер</th><th>Спроб</th><th>Стан</th><th>Відповідь магазину</th></tr>
{{range .Deliveries}}<tr><td>{{time .At}}</td><td>{{.Type}}</td><td><code>{{short .ID}}</code></td><td>{{.Tries}}</td>
<td>{{if eq .Status "delivered"}}<span class="ok">доставлено</span>{{else if eq .Status "gave_up"}}<span class="bad">банк здався</span>{{else}}чекає{{end}}</td><td>{{.Last}}</td></tr>
{{else}}<tr><td colspan="6" class="mute">Ще нічого не надсилали</td></tr>{{end}}</table></div></div>
<div class="card"><h2>Рахунки</h2><div class="scroll"><table>
<tr><th>Час</th><th>Опис</th><th>Сума</th><th>Стан</th><th>Картка</th></tr>
{{range .Invoices}}<tr><td>{{time .CreatedAt}}</td><td>{{.Description}}</td><td>{{money .Amount}}</td><td>{{.Status}}</td><td>{{if .Card}}•••• {{.Card}}{{end}}</td></tr>
{{else}}<tr><td colspan="5" class="mute">Рахунків ще немає</td></tr>{{end}}</table></div></div>
</main></body></html>{{end}}
`))

type payView struct {
	Title string
	Wide  bool
	Inv   *Invoice
	State string // open, 3ds, paid, refunded, expired
	Card  string
	Error string
}

func render(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	pages.ExecuteTemplate(w, name, data)
}

// state is what the buyer can do with an invoice now. Callers hold the lock.
func state(inv *Invoice) string {
	if inv.Status == "open" && time.Now().After(inv.ExpiresAt) {
		inv.Status = "expired"
	}
	return inv.Status
}

func (b *Bank) payPage(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	inv := b.Invoices[r.PathValue("id")]
	if inv == nil {
		http.NotFound(w, r)
		return
	}
	render(w, 200, "pay", payView{Title: "Оплата", Inv: inv, State: state(inv)})
}

func (b *Bank) pay(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<14)
	card := strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' {
			return c
		}
		return -1
	}, r.FormValue("card"))
	code := strings.TrimSpace(r.FormValue("code"))

	b.mu.Lock()
	defer b.mu.Unlock()
	inv := b.Invoices[r.PathValue("id")]
	if inv == nil {
		http.NotFound(w, r)
		return
	}
	view := payView{Title: "Оплата", Inv: inv, State: state(inv), Card: r.FormValue("card")}
	if view.State != "open" {
		render(w, 200, "pay", view) // paid in another tab, or too late
		return
	}
	decline := func(reason string) {
		b.notify(inv, "invoice.failed", reason)
		b.save()
		view.Error = "Банк відхилив платіж: " + reason
		render(w, 200, "pay", view)
	}
	delay := 0
	switch card {
	case cardOK:
	case cardSlow:
		delay = 15
	case cardDecline:
		decline("недостатньо коштів")
		return
	case card3DS:
		if code == "" {
			view.State = "3ds"
			render(w, 200, "pay", view)
			return
		}
		if code != code3DS {
			decline("невірний код підтвердження")
			return
		}
	default:
		view.Error = "Приймаються лише тестові картки зі списку нижче"
		render(w, 422, "pay", view)
		return
	}
	inv.Status, inv.Card = "paid", card[len(card)-4:]
	saved := b.Chaos.Delay
	b.Chaos.Delay = max(saved, delay)
	b.notify(inv, "invoice.paid", "")
	b.Chaos.Delay = saved
	b.save()
	http.Redirect(w, r, inv.ReturnURL, http.StatusSeeOther)
}

func (b *Bank) home(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var invoices []*Invoice
	for _, inv := range b.Invoices {
		invoices = append(invoices, inv)
	}
	// Newest first, and only what fits a screen.
	for i := 0; i < len(invoices); i++ {
		for j := i + 1; j < len(invoices); j++ {
			if invoices[j].CreatedAt.After(invoices[i].CreatedAt) {
				invoices[i], invoices[j] = invoices[j], invoices[i]
			}
		}
		if i == 24 {
			invoices = invoices[:25]
			break
		}
	}
	var deliveries []*Delivery
	for i := len(b.Deliveries) - 1; i >= 0 && len(deliveries) < 30; i-- {
		deliveries = append(deliveries, b.Deliveries[i])
	}
	render(w, 200, "home", map[string]any{"Title": "Пульт", "Wide": true, "Chaos": b.Chaos,
		"Invoices": invoices, "Deliveries": deliveries})
}

func (b *Bank) setChaos(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<12)
	delay, _ := strconv.Atoi(r.FormValue("delay"))
	drop, _ := strconv.Atoi(r.FormValue("drop"))
	b.mu.Lock()
	b.Chaos = Chaos{Twice: r.FormValue("twice") != "", Delay: min(max(delay, 0), 120), Drop: min(max(drop, 0), 5)}
	b.save()
	b.mu.Unlock()
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
