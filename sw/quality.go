package main

import (
	"fmt"
	"math"
	"sort"
)

// Local, transparent engineering rubric. The weights are not regulatory limits.
type assessment struct {
	Score    *float64    `json:"score"`
	Advisory string      `json:"advisory,omitempty"`
	Grade    string      `json:"grade"`
	Reason   string      `json:"reason"`
	Profile  string      `json:"profile"`
	Rows     []criterion `json:"rows"`
}
type criterion struct {
	Name  string  `json:"name"`
	Value string  `json:"value"`
	Cost  float64 `json:"cost"`
}

const audioRate = mpxRate / stereoDecim

type programme struct {
	samples, windows, seconds, quiet, longQuiet, quietTotal, unbalanced, activeSeconds int
	sumL, sumR                                                                         float64
	l, r                                                                               [fftN]float64
	bands                                                                              [8]float64
}

var bandEdges = [9]int{1, 4, 8, 16, 32, 64, 128, 256, 480}
var bandNames = [8]string{"31-125", "125-250", "250-500", "500-1k", "1-2k", "2-4k", "4-8k", "8-15k"}
var hannWindow = func() (w [fftN]float64) {
	for i := range w {
		w[i] = .5 - .5*math.Cos(2*math.Pi*float64(i)/fftN)
	}
	return
}()

func (p *programme) audio(l, r float64, seconds int) {
	if p.seconds >= seconds {
		return
	}
	l /= 75000
	r /= 75000
	p.sumL += l * l
	p.sumR += r * r
	// Four 32 ms Hann snapshots/s. Pack L and R into a single complex FFT.
	k := p.samples % (audioRate / 4)
	if k < fftN {
		p.l[k] = l * hannWindow[k]
		p.r[k] = r * hannWindow[k]
		if k == fftN-1 {
			fft(p.l[:], p.r[:])
			p.windows++
			for b := range p.bands {
				for j := bandEdges[b]; j < bandEdges[b+1]; j++ {
					p.bands[b] += (p.l[j]*p.l[j] + p.r[j]*p.r[j] + p.l[fftN-j]*p.l[fftN-j] + p.r[fftN-j]*p.r[fftN-j]) / (2 * fftN * fftN * .375)
				}
			}
		}
	}
	p.samples++
	if p.samples%audioRate != 0 {
		return
	}
	p.seconds++
	left, right := level(p.sumL/audioRate), level(p.sumR/audioRate)
	if max(left, right) < -55 {
		p.quiet++
		p.quietTotal++
		p.longQuiet = max(p.longQuiet, p.quiet)
	} else {
		p.quiet = 0
		p.activeSeconds++
		if math.Abs(left-right) > 3 {
			p.unbalanced++
		}
	}
	p.sumL = 0
	p.sumR = 0
}
func (a *survey) contrast() float64 {
	var out []float64
	var center float64
	for i, v := range a.spectrum {
		k := math.Abs(float64(i) - 383.5)
		if k < 80 {
			center += v
		}
		if k >= 200 && k < 340 {
			out = append(out, v)
		}
	}
	sort.Float64s(out)
	return level(center/160) - level(out[len(out)/2])
}

// Compare equal 160 kHz integration bands. This is a reception warning,
// not a determination that a transmitter interferes or fails a test.
func (a *survey) adjacentWarning(lang language) string {
	if a.demo || a.specCount < 5 {
		return ""
	}
	sum := func(center int) float64 {
		var power float64
		for _, v := range a.spectrum[center-80 : center+80] {
			power += v
		}
		return power
	}
	main, left, right := sum(384), sum(184), sum(584)
	if main <= 0 || max(left, right) <= main {
		return ""
	}
	freq := a.freq - .2
	if right > left {
		freq = a.freq + .2
	}
	return fmt.Sprintf(lang.text("На %.2f МГц сигнал сильнее на %.1f дБ. Проверьте пики при лучшем разделении каналов."), freq, level(max(left, right)/main))
}
func (a *survey) assess() assessment { return a.assessLang(ru) }
func (a *survey) assessLang(lang language) assessment {
	tr := lang.text
	f := fmt.Sprintf
	var q assessment
	prof := a.profile
	if prof == "" {
		prof = "auto"
	}
	pilot := float64(a.pilotFrames) / float64(max(1, a.frames))
	stereo := prof == "stereo" || (prof == "auto" && pilot >= .5)
	q.Profile = map[string]string{"mono": tr("Штатное моно"), "stereo": tr("Ожидается стерео"), "auto": tr("Авто · без требования стерео")}[prof]
	if prof == "auto" && stereo {
		q.Profile = tr("Авто · обнаружено стерео")
	}
	q.Grade = tr("Без оценки")
	contrast := a.contrast()
	p := &a.program
	switch {
	case a.clips > 0:
		q.Reason = tr("Перегрузка АЦП. Снизьте усиление и повторите замер.")
	case !a.demo && (a.specCount < 5 || contrast < 12):
		q.Reason = f(tr("Контраст канала %.1f дБ при минимуме 12 дБ. Проверьте приём."), contrast)
	case p.seconds == 0 || p.quietTotal*5 >= 4*p.seconds:
		q.Reason = tr("Недостаточно звука для оценки. Проверьте тишину в эфире.")
	case a.demo:
		q.Reason = tr("Тестовый сигнал. Оценка показана для проверки алгоритма.")
	default:
		q.Reason = f(tr("Контраст канала %.1f дБ. Это оценка принятого сигнала."), contrast)
	}
	if a.nearLimit > 0 && a.clips == 0 && contrast >= 12 && p.seconds > 0 && p.quietTotal*5 < 4*p.seconds {
		q.Reason = f(tr("Контраст %.1f дБ. Вблизи предела ЧМ возможна ошибка пиков."), contrast)
	}
	score := 10.
	add := func(name, value string, loss float64) {
		cost := math.Round(loss*10) / 10
		q.Rows = append(q.Rows, criterion{name, value, cost})
		score -= cost
	}
	frac := 100 * float64(a.over) / float64(max(1, a.samples))
	dev := 0.
	if frac > .001 {
		dev = min(2., .5+.65*math.Log10(frac/.001))
	}
	add(tr("Девиация выше 75 кГц"), f(tr("%.6f %% отсчётов"), frac), dev)
	add(tr("Мощность MPX"), f(tr("Макс. %+.2f dBr"), a.maxPower()), min(1., max(0., a.maxPower()/3)))
	if stereo {
		add(tr("Наличие пилота"), f(tr("%.1f %% кадров"), 100*pilot), min(2., max(0., (.99-pilot)*4)))
		if pilot >= .5 {
			out := float64(a.badPilot) / float64(a.pilotFrames)
			delta := ""
			cost := min(1., max(0., (out-.05)*2))
			if a.phaseN >= a.duration*50 {
				hz := a.phaseSum / float64(a.phaseN)
				delta = f(tr(" · сдвиг %+.2f Гц"), hz)
				if math.Abs(hz) > 2 {
					cost = max(.5, cost)
				}
			}
			add(tr("Пилот вне 6-7,5 кГц"), f("%.1f %%", 100*out)+delta, cost)
			imbalance := float64(p.unbalanced) / float64(max(1, p.activeSeconds))
			add(tr("Дисбаланс свыше 3 дБ"), f(tr("%.1f %% активных секунд"), 100*imbalance), min(1.5, max(0., (imbalance-.15)*2.5)))
		} else {
			add(tr("Параметры пилота"), tr("Недостаточно данных"), 0)
			add(tr("Баланс L / R"), tr("Недостаточно данных"), 0)
		}
	} else {
		add(tr("Наличие пилота"), f(tr("%.1f %% кадров · справочно"), 100*pilot), 0)
		add(tr("Параметры пилота"), tr("Без вычета"), 0)
		add(tr("Баланс L / R"), tr("Без вычета"), 0)
	}
	loss := 0.
	if p.longQuiet >= 5 {
		loss = min(2.5, float64(p.longQuiet)/10)
	}
	add(tr("Тишина ниже −55 dBFS"), f(tr("До %d с подряд"), p.longQuiet), loss)
	if a.clips == 0 && (a.demo || a.specCount >= 5 && contrast >= 12) && p.seconds > 0 && p.quietTotal*5 < 4*p.seconds {
		numeric := math.Round(max(0., score)*10) / 10
		q.Score = &numeric
		q.Grade = f("%.1f / 10", numeric)
		q.Advisory = a.adjacentWarning(lang)
	} else {
		for i := range q.Rows {
			q.Rows[i].Cost = 0
		}
	}
	return q
}
func (a *survey) qualityPage(p sheet) {
	tr := p.locale.text
	q := a.assessLang(p.locale)
	p.page(3, fmt.Sprintf(tr("КАЧЕСТВО ЭФИРА    /    %.2f МГц"), a.freq), a)
	bg, fg := pale, blue
	if q.Grade == "10.0 / 10" {
		bg = 0xffdf83
		fg = 0x5d3800
	}
	p.box(14, 24, 182, 23, bg)
	p.txt(18, 38.5, 53, 19, fg, true, q.Grade)
	p.txt(75, 33, 117, 11, ink, true, q.Profile)
	p.txt(75, 41, 117, 8.6, muted, false, q.Reason)
	p.txt(14, 57, 177, 11, ink, true, tr("01    Техническая оценка LibreFMscope"))
	p.txt(14, 64, 177, 8.5, muted, false, tr("Исходное значение 10. Вычеты указаны справа. Прочерк означает, что критерий не снизил оценку."))
	for i, r := range q.Rows {
		y := 74 + float64(i)*10
		p.line(14, y-6, 196, y-6, .15, border)
		p.txt(14, y, 65, 9.3, ink, true, r.Name)
		p.txt(82, y, 82, 9, muted, false, r.Value)
		cost := "-"
		c := muted
		if r.Cost > 0 {
			cost = fmt.Sprintf("−%.1f", r.Cost)
			c = alert
		}
		p.txt(176, y, 17, 10, c, true, cost)
	}
	p.txt(14, 137, 156, 11, ink, true, tr("02    Энергия звука по частотным полосам"))
	p.txt(14, 144, 182, 8.5, muted, false, tr("Среднее L и R после коррекции 50 мкс, dBFS   /   Частота, Гц   /   4 окна Ханна в секунду"))
	for db := -80; db <= 0; db += 20 {
		y := 150 - float64(db)*.6
		p.line(25, y, 196, y, .16, border)
		p.txt(14, y+1, 10, 8, muted, false, fmt.Sprint(db))
	}
	for i, v := range a.program.bands {
		x := 28 + float64(i)*21.25
		db := level(v / float64(max(1, a.program.windows)))
		h := max(0., min(48., (db+80)*.6))
		if h > 0 {
			p.box(x, 198-h, 15, h, blue)
		}
		p.txt(x, 204, 18, 8, ink, false, bandNames[i])
		val := fmt.Sprintf("%.1f", db)
		if db < -80 {
			val = "< −80"
		}
		p.txt(x, 210, 18, 8, blue, true, val)
	}
	p.box(14, 217, 182, 55, paper)
	p.txt(18, 224, 175, 10, ink, true, tr("Как читать результат"))
	for i, v := range []string{
		tr("Пороги и веса выбраны для мониторинга. Это не нормативный балл и не оценка художественного качества."),
		tr("За частые пики снимается до 2 баллов, за MPX выше 0 dBr до 1, за тишину от 5 с до 2,5."),
		tr("Для стерео учитываются пропадания пилота (до 2), его уровень и частота (до 1) и баланс (до 1,5)."),
		tr("В режиме «Авто» стерео учитывается при наличии пилота хотя бы в половине кадров. Для контроля"),
		tr("полной потери стерео явно задайте требование. Для сравнения станций выбирайте одинаковые профили."),
		tr("Спектр зависит от программы и ширины полос. АЧХ тракта требует известного испытательного сигнала."),
		tr("Гистограмма и спектр помогают найти причину. Речь, паузы и панорама записи могут влиять на оценку."),
	} {
		p.txt(18, 231+float64(i)*5.7, 174, 8.5, ink, false, v)
	}
}
