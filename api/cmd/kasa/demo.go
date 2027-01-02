package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kasa/api/internal/app"
	"kasa/api/internal/catalog"
	"kasa/api/internal/checkout"
	"kasa/api/internal/identity"
	"kasa/api/internal/ledger"
	"kasa/api/internal/payments"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/web"
	"kasa/api/internal/tenancy"
)

// The demo fills an empty database so that every page has something to
// show. Organizers and events are written directly; the sales are real:
// each order is placed by the same code a buyer uses and paid at the test
// bank, whose webhook the running server receives. So the server and the
// bank must be up (./dev.sh starts everything in the right order).

const (
	demoPassword  = "demo-demo-demo"
	adminPassword = "admin-admin-admin"
)

type demoType struct {
	name, about  string
	price, seats int
}

// demoHalls are halls drawn by hand, the way an organizer draws them in
// the cabinet. A letter is a seat of the ticket type that begins with it;
// a dot is an empty place: an aisle, a step, the sound desk.
var demoHalls = map[string][]string{
	"Кайдашева сім’я. Перезавантаження": {
		"..ППП.ППП..",
		".ПППП.ПППП.",
		"ППППП.ППППП",
		"ППППП.ППППП",
		"...........",
		"АААА...АААА",
		"ААААА.ААААА",
		".АААА.АААА.",
	},
	"Зимовий вечір: квартет Марти Гай": {
		"..ПППП.ПППП..",
		".ПП.......ПП.",
	},
}

// demoHall turns a drawing into seats.
func demoHall(drawing []string, types map[rune]string) (spots []catalog.Spot) {
	for y, line := range drawing {
		for x, letter := range []rune(line) {
			if id, ok := types[letter]; ok {
				spots = append(spots, catalog.Spot{TypeID: id, X: x, Y: y})
			}
		}
	}
	return spots
}

type demoEvent struct {
	title, summary, about, category, venue, city string
	inDays, hour                                 int
	types                                        []demoType
	orders                                       int  // how many sales to make
	publish                                      bool // false: left as a draft
}

type demoOrganizer struct {
	slug, name, about, accent, owner, ownerName, status string
	events                                              []demoEvent
}

var demoData = []demoOrganizer{
	{
		slug: "dakh", name: "Джаз на даху", accent: "#c2410c", owner: "demo@kasa.localhost", ownerName: "Олена Коваль", status: "active",
		about: "Камерні концерти на даху старого заводу в Києві. Живий звук, сто двадцять місць і місто внизу.",
		events: []demoEvent{
			{title: "Зимовий вечір: квартет Марти Гай", category: "concert", venue: "Дах «Арсенал-12»", city: "Київ", inDays: 9, hour: 19, orders: 46, publish: true,
				summary: "Стандарти Еллінгтона й власні теми квартету під скляним куполом.",
				about:   "Квартет Марти Гай грає програму «Сніг на клавішах»: Еллінгтон, Монк і п’ять власних композицій.\n\nДах опалюється, гардероб працює. Двері відчиняються о 18:00, початок о 19:00. Тривалість: дві години з антрактом.\n\nСтолик розрахований на двох, напої замовляються окремо.",
				types:   []demoType{{"Стоячий", "Вільна зона біля сцени", 450_00, 120}, {"Місце за столиком", "Столик на двох, ціна за одне місце", 900_00, 40}, {"Перший ряд", "Крісла за два метри від музикантів", 1500_00, 12}}},
			{title: "Вініл і вино", category: "concert", venue: "Дах «Арсенал-12»", city: "Київ", inDays: 23, hour: 20, orders: 14, publish: true,
				summary: "Вечір рідкісних платівок: український джаз сімдесятих із колекції Остапа Рудого.",
				about:   "Колекціонер Остап Рудий привозить сорок платівок, яких немає в мережі, і розповідає історію кожної.\n\nУ ціну квитка входить келих вина з Закарпаття.",
				types:   []demoType{{"Вхідний", "Келих вина в подарунок", 380_00, 80}}},
			{title: "Колядки на даху", category: "concert", venue: "Дах «Арсенал-12»", city: "Київ", inDays: 4, hour: 17, orders: 22, publish: true,
				summary: "Співаємо разом. Вхід вільний, але місць небагато: візьміть квиток.",
				about:   "Хор «Щедрик-бенд» і всі охочі. Тексти роздамо на вході, глінтвейн за донат на ЗСУ.",
				types:   []demoType{{"Вільний вхід", "Один квиток на одну людину", 0, 150}}},
			{title: "Біг-бенд: новорічний концерт", category: "concert", venue: "Дах «Арсенал-12»", city: "Київ", inDays: 2, hour: 19, orders: 38, publish: true,
				summary: "Сімнадцять музикантів і Глен Міллер на повну гучність.",
				about:   "Традиційний концерт, яким ми відкриваємо рік.",
				types:   []demoType{{"Стоячий", "", 500_00, 120}, {"Місце за столиком", "", 950_00, 40}}},
			{title: "Імпровізація для початківців", category: "lecture", venue: "Дах «Арсенал-12»", city: "Київ", inDays: 30, hour: 12, publish: false,
				summary: "Майстер-клас: як перестати боятися помилитися.",
				about:   "Чернетка: дату ще узгоджуємо.",
				types:   []demoType{{"Учасник", "З власним інструментом", 600_00, 25}}},
		},
	},
	{
		slug: "mala-scena", name: "Мала сцена", accent: "#7c3aed", owner: "teatr@kasa.localhost", ownerName: "Андрій Мельник", status: "active",
		about: "Незалежний театр у Львові. Шістдесят крісел, жодного мікрофона.",
		events: []demoEvent{
			{title: "Кайдашева сім’я. Перезавантаження", category: "theatre", venue: "Мала сцена, вул. Вірменська", city: "Львів", inDays: 6, hour: 18, orders: 19, publish: true,
				summary: "Нечуй-Левицький у декораціях сучасної кухні. Комедія на дві дії.",
				about:   "Груша стала парковкою, а сварка лишилася тією самою. Режисерка Ірина Савчук, у ролях шестеро акторів трупи.\n\nТривалість 2 години 10 хвилин. 16+.",
				types:   []demoType{{"Партер", "Чотири ряди біля сцени", 420_00, 36}, {"Амфітеатр", "Три ряди на підвищенні", 300_00, 24}}},
			{title: "Лісова пісня при свічках", category: "theatre", venue: "Мала сцена, вул. Вірменська", city: "Львів", inDays: 15, hour: 19, orders: 12, publish: true,
				summary: "Читання драми Лесі Українки з живою бандурою.",
				about:   "Без декорацій і світла: лише голоси, бандура й сто свічок.",
				types:   []demoType{{"Вхідний", "Вільна розсадка", 280_00, 60}}},
			{title: "Вечір без сценарію", category: "theatre", venue: "Мала сцена, вул. Вірменська", city: "Львів", inDays: 12, hour: 19, orders: 9, publish: true,
				summary: "Імпровізація: сюжет придумує зал.",
				about:   "Ви називаєте місце, професію і слово. Актори грають виставу, якої ще не існувало.",
				types:   []demoType{{"Вхідний", "Вільна розсадка", 250_00, 60}, {"Студентський", "За студентським квитком", 150_00, 15}}},
		},
	},
	{
		slug: "smikh", name: "Сміхотерапія", accent: "#0f766e", owner: "standup@kasa.localhost", ownerName: "Тарас Гнатюк", status: "active",
		about: "Стендап українською в Харкові та Одесі. Сміємося з усього, крім глядачів у першому ряду. Ну, майже.",
		events: []demoEvent{
			{title: "Стендап без цензури", category: "standup", venue: "Клуб «Підвал»", city: "Харків", inDays: 3, hour: 19, orders: 27, publish: true,
				summary: "Четверо коміків, година сорок, жодної забороненої теми.",
				about:   "18+. Перший ряд бере участь у концерті, хоче він цього чи ні.",
				types:   []demoType{{"Зал", "", 350_00, 90}, {"Перший ряд", "На власний ризик", 500_00, 10}}},
			{title: "Відкритий мікрофон", category: "standup", venue: "Кав’ярня «Зерно»", city: "Одеса", inDays: 11, hour: 18, orders: 8, publish: true,
				summary: "Новачки пробують матеріал. П’ять хвилин на кожного.",
				about:   "Хочете виступити? Напишіть нам. Хочете подивитися? Беріть квиток.",
				types:   []demoType{{"Глядач", "", 150_00, 50}}},
		},
	},
	{
		slug: "likhtari", name: "Фестиваль «Ліхтарі»", accent: "#b45309", owner: "fest@kasa.localhost", ownerName: "Соломія Бойко", status: "pending",
		about: "Вуличний фестиваль світла в Ужгороді. Чекаємо на перевірку платформи.",
		events: []demoEvent{
			{title: "Ніч ліхтарів", category: "festival", venue: "Набережна Незалежності", city: "Ужгород", inDays: 40, hour: 18, publish: false,
				summary: "Три сцени, ярмарок і тисяча паперових ліхтарів.",
				about:   "Чернетка.",
				types:   []demoType{{"Вхідний", "", 200_00, 800}}},
		},
	},
}

var (
	firstNames = []string{"Олена", "Андрій", "Марія", "Тарас", "Ірина", "Богдан", "Соломія", "Остап", "Наталя", "Юрій",
		"Катерина", "Дмитро", "Оксана", "Назар", "Анна", "Василь", "Дарина", "Максим", "Леся", "Роман"}
	lastNames = []string{"Шевченко", "Коваленко", "Бондар", "Ткаченко", "Мельник", "Кравець", "Гнатюк", "Савчук", "Лисенко", "Руденко",
		"Поліщук", "Марченко", "Олійник", "Мороз", "Павленко", "Ткачук", "Бойко", "Кузьменко", "Петренко", "Захарчук"}
)

func demo(ctx context.Context, a *app.App) error {
	if a.Config.Env == "prod" && a.Config.AdminPassword == "" {
		return errors.New("set ADMIN_PASSWORD before filling a production database")
	}
	if a.Config.Provider != "testbank" {
		return errors.New("the demo pays at the test bank: set PAYMENT_PROVIDER=testbank")
	}
	var organizers int
	if err := a.DB.System(ctx, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from organizers`).Scan(&organizers)
	}); err != nil {
		return err
	}
	if organizers > 0 {
		return errors.New("the database is not empty; the demo only fills a new one")
	}
	if err := reachable(ctx, a.Config.BankURL+"/healthz"); err != nil {
		return fmt.Errorf("the test bank is not running at %s: %w", a.Config.BankURL, err)
	}
	if err := reachable(ctx, a.Config.PublicAPIURL+"/healthz"); err != nil {
		return fmt.Errorf("the server is not running at %s (it must receive the bank's webhooks): %w", a.Config.PublicAPIURL, err)
	}

	random := rand.New(rand.NewPCG(2027, 1))
	type sale struct {
		orderID string
		at      time.Time
	}
	var sales []sale
	type placed struct {
		org   tenancy.Organizer
		event string
		types []string
		spec  demoEvent
	}
	var shelves []placed
	seated := map[string]bool{} // ticket types that are sold by seat

	// 1. People, organizers, events.
	err := a.DB.System(ctx, func(tx db.Tx) error {
		adminPass := a.Config.AdminPassword
		if adminPass == "" {
			adminPass = adminPassword
		}
		role := "admin"
		if _, err := identity.Create(ctx, tx, a.Config.AdminEmail, "Адміністратор Каси", adminPass, &role); err != nil {
			return err
		}
		for _, o := range demoData {
			owner, err := identity.Create(ctx, tx, o.owner, o.ownerName, demoPassword, nil)
			if err != nil {
				return err
			}
			org, err := tenancy.Create(ctx, tx, o.slug, o.name, o.owner, a.Config.DefaultFeeBps, o.status)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `update organizers set description = $2, accent = $3, iban = $4 where id = $1`,
				org.ID, o.about, o.accent, demoIBAN(random)); err != nil {
				return err
			}
			org.Status = o.status
			if err := tenancy.AddMember(ctx, tx, org.ID, owner.ID, tenancy.Owner); err != nil {
				return err
			}
			for i, e := range o.events {
				starts := time.Now().AddDate(0, 0, e.inDays).Truncate(24 * time.Hour).Add(time.Duration(e.hour-2) * time.Hour)
				status := "draft"
				if e.publish {
					status = "published"
				}
				eventID := web.NewID()
				if _, err := tx.Exec(ctx, `insert into events (id, organizer_id, slug, title, summary, description, category,
					venue, city, starts_at, ends_at, cover, status) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
					eventID, org.ID, catalog.Slugify(e.title), e.title, e.summary, e.about, e.category, e.venue, e.city,
					starts, starts.Add(2*time.Hour), fmt.Sprintf("p%d", (i+len(o.slug))%6+1), status); err != nil {
					return err
				}
				var typeIDs []string
				letters := map[rune]string{}
				for position, t := range e.types {
					id := web.NewID()
					typeIDs = append(typeIDs, id)
					if _, err := tx.Exec(ctx, `insert into ticket_types (id, organizer_id, event_id, name, description, price, capacity, position)
						values ($1, $2, $3, $4, $5, $6, $7, $8)`, id, org.ID, eventID, t.name, t.about, t.price, t.seats, position); err != nil {
						return err
					}
					if drawing := demoHalls[e.title]; strings.ContainsRune(strings.Join(drawing, ""), []rune(t.name)[0]) {
						letters[[]rune(t.name)[0]] = id
						seated[id] = true
					}
				}
				if err := catalog.Draw(ctx, tx, org.ID, eventID, demoHall(demoHalls[e.title], letters)); err != nil {
					return err
				}
				shelves = append(shelves, placed{org: org, event: eventID, types: typeIDs, spec: e})
			}
			if o.slug == "dakh" {
				// A team, promo codes and the organizer's own domain.
				for _, m := range []struct{ email, name, role string }{
					{"manager@kasa.localhost", "Ігор Ткачук", tenancy.Manager},
					{"door@kasa.localhost", "Зоряна Мороз", tenancy.Checker}} {
					u, err := identity.Create(ctx, tx, m.email, m.name, demoPassword, nil)
					if err != nil {
						return err
					}
					if err := tenancy.AddMember(ctx, tx, org.ID, u.ID, m.role); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(ctx, `insert into promo_codes (id, organizer_id, code, percent, max_uses) values
					($1, $3, 'ZYMA10', 10, null), ($2, $3, 'DRUZI', 25, 20)`, web.NewID(), web.NewID(), org.ID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `insert into domains (id, organizer_id, hostname, token, status, verified_at, checked_at)
					values ($1, $2, 'jazz.localhost', 'demo', 'verified', now(), now())`, web.NewID(), org.ID); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	slog.Info("organizers and events are in place")

	// 2. Sales, through the same code and the same bank as a real buyer.
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // we do not need the page the bank sends the buyer to
	}}
	for _, shelf := range shelves {
		for n := 0; n < shelf.spec.orders; n++ {
			// More sales closer to today, as before a real event.
			daysAgo := int(28 * random.Float64() * random.Float64())
			at := time.Now().Add(-time.Duration(daysAgo)*24*time.Hour - time.Duration(random.IntN(600))*time.Minute)
			name := firstNames[random.IntN(len(firstNames))] + " " + lastNames[random.IntN(len(lastNames))]
			want := checkout.Want{TypeID: shelf.types[random.IntN(len(shelf.types))], Quantity: 1 + random.IntN(3)}
			if seated[want.TypeID] {
				// People who come together sit together.
				if want.Seats, err = neighbours(ctx, a, want.TypeID, want.Quantity, random); err != nil {
					return err
				}
				if len(want.Seats) == 0 {
					continue // the hall is full
				}
			}
			request := checkout.Request{
				EventID: shelf.event, Name: name,
				Email: fmt.Sprintf("buyer%d@example.com", len(sales)+1),
				Items: []checkout.Want{want},
			}
			if shelf.org.Slug == "dakh" && random.IntN(6) == 0 {
				request.Promo = "ZYMA10"
			}
			order, err := a.Checkout.Place(ctx, shelf.org, request)
			if errors.Is(err, catalog.ErrSoldOut) {
				continue
			}
			if err != nil {
				return fmt.Errorf("order for %q: %w", shelf.spec.title, err)
			}
			sales = append(sales, sale{order.ID, at})
			if order.Total == 0 {
				continue // a free ticket is complete without a payment
			}
			page, err := a.Payments.Start(ctx, shelf.org.ID, order.ID, order.Total, shelf.spec.title,
				a.Config.OrganizerURL(shelf.org.Slug), time.Until(order.ExpiresAt))
			if err != nil {
				return err
			}
			// The buyer's browser would open `page`; we post the card form.
			pay := a.Config.BankURL + page[strings.Index(page, "/pay/"):]
			res, err := client.PostForm(pay, url.Values{"card": {"4242 4242 4242 4242"}, "expiry": {"12/30"}, "cvv": {"123"}})
			if err != nil {
				return fmt.Errorf("paying at the bank: %w", err)
			}
			web.Drain(res.Body)
			if res.StatusCode != http.StatusSeeOther {
				return fmt.Errorf("the bank answered %d to a payment", res.StatusCode)
			}
		}
	}
	slog.Info("orders are placed and paid, waiting for the bank's webhooks", "orders", len(sales))

	// 3. Wait until the running server has processed every webhook.
	deadline := time.Now().Add(90 * time.Second)
	for {
		var pending int
		if err := a.DB.System(ctx, func(tx db.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from orders where status = 'pending'`).Scan(&pending)
		}); err != nil {
			return err
		}
		if pending == 0 {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%d orders are still unpaid: are the bank's webhooks reaching the server?", pending)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}

	// 4. History: spread the sales over the last month, let one concert
	// pass, pay one organizer out and return one order.
	return a.DB.System(ctx, func(tx db.Tx) error {
		for _, s := range sales {
			if _, err := tx.Exec(ctx, `update orders set created_at = $2, paid_at = $2 where id = $1`, s.orderID, s.at); err != nil {
				return err
			}
		}
		var pastEvent string
		if err := tx.QueryRow(ctx, `update events set starts_at = starts_at - interval '5 days', ends_at = ends_at - interval '5 days'
			where title like 'Біг-бенд%' returning id`).Scan(&pastEvent); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update orders set created_at = created_at - interval '5 days', paid_at = paid_at - interval '5 days'
			where event_id = $1`, pastEvent); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update tickets set status = 'used', used_at = (select starts_at from events where id = $1) - random() * interval '50 minutes'
			where event_id = $1 and abs(hashtext(code)) % 10 < 8`, pastEvent); err != nil {
			return err
		}
		dakh, err := tenancy.BySlug(ctx, tx, "dakh")
		if err != nil {
			return err
		}
		var owner string
		if err := tx.QueryRow(ctx, `select user_id from memberships where organizer_id = $1 and role = 'owner'`, dakh.ID).Scan(&owner); err != nil {
			return err
		}
		for _, p := range []struct {
			amount int
			status string
		}{{15_000_00, "paid"}, {4_000_00, "requested"}} {
			id := web.NewID()
			if _, err := tx.Exec(ctx, `insert into payouts (id, organizer_id, amount, iban, status, requested_by, decided_at, created_at)
				values ($1, $2, $3, $4, $5, $6, case when $5 = 'paid' then now() - interval '6 days' end,
				        now() - case when $5 = 'paid' then interval '7 days' else interval '3 hours' end)`,
				id, dakh.ID, p.amount, dakh.IBAN, p.status, owner); err != nil {
				return err
			}
			if err := ledger.Post(ctx, tx, "payout.requested", id, "Запит на виплату",
				ledger.Line{Account: ledger.Organizer, OrganizerID: dakh.ID, Amount: int64(p.amount)},
				ledger.Line{Account: ledger.Payouts, Amount: -int64(p.amount)}); err != nil {
				return err
			}
			if p.status == "paid" {
				if err := ledger.Post(ctx, tx, "payout.paid", id, "Виплату надіслано",
					ledger.Line{Account: ledger.Payouts, Amount: int64(p.amount)},
					ledger.Line{Account: ledger.Provider, Amount: -int64(p.amount)}); err != nil {
					return err
				}
			}
		}
		// One refund; the running server's worker sends it to the bank.
		var orderID string
		if err := tx.QueryRow(ctx, `select id from orders where organizer_id = $1 and status = 'paid' and total > 0
			and event_id <> $2 order by created_at limit 1`, dakh.ID, pastEvent).Scan(&orderID); err != nil {
			return err
		}
		p, err := payments.SucceededFor(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if _, err := a.Payments.Refund(ctx, tx, p, "Покупець не зможе прийти", owner); err != nil {
			return err
		}
		slog.Info("the demo is ready", "site", a.Config.RootURL(),
			"organizer", "demo@kasa.localhost / "+demoPassword, "platform", a.Config.AdminEmail+" / "+adminPassword)
		return nil
	})
}

func reachable(ctx context.Context, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	web.Drain(res.Body)
	if res.StatusCode != 200 {
		return fmt.Errorf("answered %d", res.StatusCode)
	}
	return nil
}

// demoIBAN makes a made-up Ukrainian IBAN with correct check digits.
func demoIBAN(random *rand.Rand) string {
	bban := "305299" // a bank code
	for len(bban) < 25 {
		bban += fmt.Sprint(random.IntN(10))
	}
	rem := 0
	for _, c := range bban + "301000" { // "UA00" moved to the end, letters as numbers
		rem = (rem*10 + int(c-'0')) % 97
	}
	return fmt.Sprintf("UA%02d%s", 98-rem, bban)
}

// neighbours finds up to n free seats side by side in one row of a hall.
func neighbours(ctx context.Context, a *app.App, typeID string, n int, random *rand.Rand) ([]string, error) {
	var free []catalog.Seat
	err := a.DB.System(ctx, func(tx db.Tx) (e error) {
		free, e = db.All[catalog.Seat](ctx, tx, `select id, ticket_type_id, row, number, status, x, y from seats
			where ticket_type_id = $1 and status = 'free' order by row, number`, typeID)
		return e
	})
	if err != nil || len(free) == 0 {
		return nil, err
	}
	start := random.IntN(len(free))
	picked := []string{free[start].ID}
	for i := start + 1; i < len(free) && len(picked) < n; i++ {
		if free[i].Row != free[i-1].Row || free[i].Number != free[i-1].Number+1 {
			break
		}
		picked = append(picked, free[i].ID)
	}
	return picked, nil
}
