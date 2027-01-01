package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"github.com/go-pdf/fpdf"
	"math"
	"strings"
)

//go:embed fonts/Sans.ttf
var regular []byte

//go:embed fonts/Sans-Bold.ttf
var heavy []byte

const (
	ink    = 0x1f2c46
	blue   = 0x194bb9
	muted  = 0x54637b
	pale   = 0xeaf0fd
	paper  = 0xf5f4ee
	border = 0xc9d1e0
	alert  = 0xc23a12
)

type sheet struct {
	*fpdf.Fpdf
	locale language
}

func rgb(c int) (int, int, int)               { return c >> 16, (c >> 8) & 255, c & 255 }
func (p sheet) box(x, y, w, h float64, c int) { p.SetFillColor(rgb(c)); p.Rect(x, y, w, h, "F") }
func (p sheet) line(x, y, r, b, weight float64, c int) {
	p.SetDrawColor(rgb(c))
	p.SetLineWidth(weight)
	p.Line(x, y, r, b)
}
func (p sheet) txt(x, y, width, size float64, c int, bold bool, s string) {
	style := ""
	if bold {
		style = "B"
	}
	p.SetFont("Scope", style, size)
	p.SetTextColor(rgb(c))
	if l := p.GetStringWidth(s); l > width {
		p.SetFontSize(math.Max(7, size*width/l))
		chars := []rune(s)
		for len(chars) > 0 && p.GetStringWidth(s) > width {
			chars = chars[:len(chars)-1]
			s = string(chars) + "…"
		}
	}
	p.Text(x, y, s)
}
func (p sheet) page(n int, label string, a *survey) {
	tr := p.locale.text
	p.AddPage()
	p.box(0, 0, 210, 2, blue)
	p.txt(14, 14, 55, 15, blue, true, "LibreFMscope")
	p.txt(65, 13.7, 99, 9, muted, true, label)
	p.txt(161, 13.7, 35, 9, blue, true, fmt.Sprintf("%s   ·   %02d / 03", publicVersion, n))
	p.line(14, 18, 196, 18, .3, border)
	p.line(14, 277, 196, 277, .25, border)
	p.txt(14, 282.7, 87, 8, ink, true, tr(projectAuthor)+".")
	p.txt(103, 282.7, 39, 8, blue, true, projectEmail)
	p.LinkString(103, 279, 39, 5, "mailto:"+projectEmail)
	p.txt(145, 282.7, 51, 8, blue, true, "Telegram  "+projectTelegram)
	p.LinkString(145, 279, 51, 5, "https://t.me/Denisfk1985")
	p.txt(14, 288, 179, 8, muted, false, tr(projectCredit))
}
func (a *survey) render() ([]byte, error) { return a.renderLang(ru) }
func (a *survey) renderLang(lang language) ([]byte, error) {
	tr := lang.text
	p := sheet{fpdf.New("P", "mm", "A4", ""), lang}
	p.SetMargins(0, 0, 0)
	p.SetAutoPageBreak(false, 0)
	p.SetCreationDate(a.start.UTC())
	p.SetModificationDate(a.start.UTC())
	p.SetTitle(fmt.Sprintf(tr("Мониторинг FM · %.2f МГц"), a.freq), true)
	p.SetAuthor(tr("Денис Корякин · ")+projectEmail+" · "+projectTelegram, true)
	p.AddUTF8FontFromBytes("Scope", "", regular)
	p.AddUTF8FontFromBytes("Scope", "B", heavy)
	f := fmt.Sprintf
	n, nf := float64(a.samples), float64(a.frames)
	peak := math.Max(-a.low, a.high) / 1000
	pilot := a.pilotFrames*2 > a.frames
	r := a.lastRDS
	name := a.station
	if name == "" && a.good > 0 {
		name = clean(r.PS, 30)
	}
	if name == "" {
		name = tr("Радиостанция FM")
	}
	site := a.site
	if site == "" {
		site = tr("Место приёма не указано")
	}
	mode := map[string]string{"manual": tr("Ручное"), "slow_attack": tr("Медленная АРУ"), "fast_attack": tr("Быстрая АРУ")}[a.mode]
	label := tr("МОНИТОРИНГ РАДИОСТАНЦИИ")
	if a.demo {
		label = tr("ДЕМО   /   СИНТЕТИЧЕСКИЙ СИГНАЛ")
	}
	recorded := a.fileRate > 0
	if recorded {
		label = tr("ЗАПИСЬ I/Q   /   ПОВТОРНЫЙ АНАЛИЗ")
	}
	p.page(1, label, a)
	q := a.assessLang(lang)
	gradeTitle := tr("ОЦЕНКА ЭФИРА")
	bg, fg := pale, blue
	if q.Grade == "10.0 / 10" {
		gradeTitle = tr("ВЫСШИЙ БАЛЛ")
		bg = 0xffdf83
		fg = 0x5d3800
	}
	if q.Grade == tr("Без оценки") {
		gradeTitle = tr("Требуется проверка")
		bg = paper
		fg = alert
	}
	p.box(155, 23, 41, 24, bg)
	p.txt(158, 29, 35, 7.4, fg, true, gradeTitle)
	p.txt(158, 38, 35, 16, fg, true, q.Grade)
	p.txt(158, 44, 35, 7.4, fg, false, tr("Подробности на стр. 3"))
	p.box(14, 23, 63, 24, blue)
	p.txt(18, 37.6, 55, 21, 0xffffff, true, f(tr("%.2f МГц"), a.freq))
	p.txt(81, 31, 72, 15, ink, true, name)
	p.txt(81, 38, 72, 9, muted, false, site)
	stamp := a.start.Format("02.01.2006   15:04:05   UTC-07:00")
	if recorded {
		stamp = a.start.Format("02.01.2006   15:04:05")
	}
	p.txt(81, 44.5, 72, 9, ink, true, stamp+f(tr("     /     %d мин"), a.duration/60))
	device := f(tr("LibreSDR Rev.5   /   RX1   ·   %s   ·   %d дБ на старте   /   MPX 256 квыб/с   /   Время ПК"), mode, a.gain)
	if recorded {
		device = f(tr("Запись I/Q %g Мвыб/с   /   Модель ПЛИС   /   MPX 256 квыб/с   /   Интервал %d-%d с   /   Время из имени файла"), float64(a.fileRate)/1e6, a.fileStart, a.fileStart+a.duration)
	}
	p.txt(14, 54, 180, 9, muted, false, device)
	p.box(14, 59, 182, 19, pale)
	for i, k := range []string{tr("ПИК ДЕВИАЦИИ"), tr("МАКС. MPX ЗА 60 С"), tr("СРЕДНИЙ RF"), tr("ОТСЧЁТЫ > 75 кГц")} {
		x := 18 + float64(i)*45
		p.txt(x, 65, 41, 7.8, muted, true, k)
		val := []string{f(tr("%.2f кГц"), peak), f("%+.2f dBr", a.maxPower()), f("%.1f dBFS", level(a.power/nf)), f("%.6f %%", 100*float64(a.over)/n)}[i]
		c := blue
		if i == 0 && peak > 75 || i == 1 && a.maxPower() > 0 || i == 3 && a.over > 0 {
			c = alert
		}
		p.txt(x, 74, 41, 13, c, true, val)
	}
	y := 86.0
	title := func(label string) { p.txt(14, y, 180, 10, blue, true, label); y += 3 }
	row := func(label, val, ref string) {
		p.line(14, y, 196, y, .16, border)
		p.txt(14, y+5.4, 53, 8.9, muted, false, label)
		p.txt(69, y+5.4, 63, 8.9, ink, true, val)
		p.txt(135, y+5.4, 61, 8.2, muted, false, ref)
		y += 8.5
	}
	title(tr("01    Радиоканал и модуляция"))
	if recorded {
		row(tr("Ср. RF по записи"), f("%.1f dBFS", level(a.power/nf)), tr("Среднее по каналу из I/Q"))
	} else {
		row(tr("RF · минимум / максимум"), f("%.1f / %.1f dBFS", a.rfLow, a.rfHigh), tr("Цифровой уровень приёмника"))
	}
	row(tr("Смещение несущей"), f(tr("%+.1f Гц"), a.sumOffset/n), tr("От настройки, без поправки"))
	row(tr("Девиация · мин. / макс."), f(tr("%+.2f / %+.2f кГц"), a.low/1000, a.high/1000), tr("Номинал ±75 кГц"))
	row(tr("Девиация · RMS"), f(tr("%.2f кГц"), math.Sqrt(a.squares/n)/1000), tr("По всем отсчётам без DC"))
	row(tr("Отсчёты за ±75 кГц"), f(tr("%d из %d"), a.over, a.samples), tr("Единичный пик требует проверки"))
	row(tr("Мощность MPX · макс."), f("%+.2f dBr", a.maxPower()), tr("Ориентир 0 dBr за 60 с"))
	y += 5
	title(tr("02    Стереосигнал и звук"))
	freq, amp, spread := "-", "-", "-"
	if pilot {
		if a.phaseN >= a.duration*50 {
			freq = f(tr("%.2f Гц"), 19000+a.phaseSum/float64(a.phaseN))
		}
		amp = f(tr("%.2f кГц"), a.pilot/float64(a.pilotFrames))
		spread = f(tr("Мин. %.2f   /   макс. %.2f кГц"), a.pilotLow, a.pilotHigh)
	}
	row(tr("Кадры с пилотом"), f("%.1f %%", 100*float64(a.pilotFrames)/nf), tr("Порог обнаружения 1,5 кГц"))
	row(tr("Частота пилота"), freq, tr("Установка 19 000 ± 2 Гц"))
	row(tr("Девиация от пилота"), amp, tr("Ориентир 6,00-7,50 кГц"))
	row(tr("Девиация пилота · пределы"), spread, tr("Кадры с обнаруженным пилотом"))
	row(tr("Звук L / R · RMS"), f("%.1f / %.1f dBFS", level(a.lpower/nf), level(a.rpower/nf)), tr("До коррекции 50 мкс"))
	row(tr("Звук L / R · пики"), f("%.1f / %.1f dBFS", a.peakL, a.peakR), tr("Максимум за весь интервал"))
	balance := tr("Стерео не подтверждено")
	if pilot && a.rpower > 0 && a.lpower > 0 {
		balance = f(tr("%+.2f дБ   /   %.3f"), level(a.lpower/a.rpower), a.corr/nf)
	}
	row(tr("Баланс L−R / корреляция"), balance, tr("Плюс означает перевес L"))
	y += 5
	title(tr("03    RDS и достоверность"))
	text, pi, mag := "-", tr("Нет подтверждённых групп"), "-"
	if a.good > 0 {
		pi = strings.TrimSpace(r.PI + "   " + clean(r.PS, 16))
		if pi == "" {
			pi = "-"
		}
		if r.RadioText != "" {
			text = clean(r.RadioText, 90)
		}
		if a.validRDS > 0 {
			mag = f(tr("Вклад RDS ≈ %.2f кГц"), a.rdsLevel/float64(a.validRDS))
		}
	}
	row("PI / PS", pi, mag)
	row(tr("Группы CRC · верно / сбой"), f("%d / %d", a.good, a.bad), tr("После синхронизации, не BER"))
	p.txt(14, y+5.3, 25, 8.3, muted, false, "RadioText")
	p.txt(39, y+5.3, 156, 8.5, ink, false, text)
	if a.nearLimit > 0 {
		p.txt(14, 244, 182, 8.5, alert, true, f(tr("У предела ЧМ ±128 кГц до удаления DC отмечено %d отсч. Пик и оценка модуляции требуют проверки."), a.nearLimit))
	}
	p.box(14, 251, 182, 21, paper)
	info := f(tr("Потери буфера отсутствуют. Перегрузок АЦП за интервал нет. Кадров %d."), a.frames)
	color := ink
	if a.clips > 0 {
		color = alert
		info = f(tr("Отсчёты на пределе АЦП (%d). Проверьте усиление и повторите замер."), a.clips)
	}
	if recorded && a.clips == 0 {
		info = f(tr("Предельных отсчётов в I/Q нет. Обработано кадров %d."), a.frames)
	}
	p.txt(17, 257, 176, 9, color, true, info)
	hint := tr("Диагностический замер без метрологической поверки. Ограничения метода приведены на стр. 2.")
	if a.duration < 900 {
		hint = tr("Быстрый замер. Для оценки девиации повторите наблюдение продолжительностью не менее 15 минут.")
	}
	if q.Advisory != "" {
		hint = q.Advisory
	}
	if q.Grade == tr("Без оценки") {
		hint = q.Reason
	}
	p.txt(17, 263, 176, 8.5, muted, q.Advisory != "", hint)
	p.txt(17, 268.5, 176, 8.5, muted, false, tr("Оценка на стр. 3. Данные приёма не заменяют официальный протокол радиоконтроля."))
	a.graphs(p)
	a.qualityPage(p)
	var b bytes.Buffer
	err := p.Output(&b)
	return b.Bytes(), err
}
