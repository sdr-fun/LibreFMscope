package main

import (
	"fmt"
	"math"
)

// The spectral display uses the same relative guide as the live view.
// RF power is the reference because no unmodulated carrier is available.
func maskDB(k float64) float64 {
	if k <= 300 {
		return -80 - .2*(k-200)
	}
	return -100 - 20*math.Log(k/300)/math.Log(2000.0/300)
}
func (a *survey) graphs(p sheet) {
	tr := p.locale.text
	f := fmt.Sprintf
	p.page(2, f(tr("ГРАФИКИ    /    %.2f МГц    /    %d мин"), a.freq, a.duration/60), a)
	axes := func(y, h, lo, hi, step, xlo, xhi float64, div int) (func(float64) float64, func(float64) float64) {
		xAt := func(v float64) float64 { return 26 + 166*(v-xlo)/(xhi-xlo) }
		yAt := func(v float64) float64 { return y + h - h*(min(hi, max(lo, v))-lo)/(hi-lo) }
		for i := lo; i <= hi; i += step {
			v := yAt(i)
			p.line(26, v, 192, v, .15, border)
			p.txt(15, v+1, 10, 7.5, muted, false, f("%.0f", i))
		}
		for i := 0; i <= div; i++ {
			v := xlo + float64(i)/float64(div)*(xhi-xlo)
			x := xAt(v)
			p.line(x, y, x, y+h, .15, border)
			p.txt(x-2, y+h+5, 10, 7.5, muted, false, f("%.0f", v))
		}
		return xAt, yAt
	}
	p.txt(14, 26, 118, 11, ink, true, tr("01    Пиковая девиация за каждую секунду"))
	p.txt(142, 26, 54, 8.5, alert, true, tr("Ориентир 75 кГц"))
	p.txt(14, 32, 175, 8.3, muted, false, tr("Модуль девиации, кГц   /   Время от начала, с"))
	hi := math.Max(100, math.Ceil(math.Max(a.high, -a.low)/25000)*25)
	x, y := axes(36, 37, 0, hi, 25, 0, float64(a.duration), 6)
	p.line(26, y(75), 192, y(75), .36, alert)
	var mx, idx int
	var prev float64
	for i, t := range a.trace {
		if t.peak > a.trace[mx].peak {
			mx = i
		}
		if i >= 59 && (idx == 0 || t.mpx > a.trace[idx].mpx) {
			idx = i
		}
		if i != 0 {
			p.line(x(float64(i)), y(prev), x(float64(i+1)), y(t.peak), .3, blue)
		}
		prev = t.peak
	}
	p.txt(14, 85, 180, 9, blue, true, f(tr("Пик %.2f кГц на %d-й секунде. Максимум MPX %+.2f dBr за интервал %d-%d с."), a.trace[mx].peak, mx+1, a.maxPower(), idx-59, idx+1))
	p.txt(14, 96, 124, 11, ink, true, tr("02    Спектр принятого сигнала"))
	p.txt(142, 96, 54, 8.5, alert, true, tr("Маска ГОСТ · фрагмент"))
	p.txt(14, 102, 180, 8.3, muted, false, tr("Уровень относительно мощности канала, дБ на 1 кГц   /   Отстройка, кГц"))
	spec := tr("Спектр канала в этом режиме недоступен.")
	if a.specCount > 0 {
		x, y = axes(106, 45, -120, 0, 30, -384, 384, 8)
		ref := level(a.power / float64(a.frames))
		var vPrev, peak float64
		var pos int
		peak = -1e9
		var values [768]float64
		var sum float64
		for j, v := range a.spectrum {
			k := float64(j) - 383.5
			values[j] = v / float64(a.specCount)
			sum += values[j]
			val := level(values[j]) - ref
			if j > 0 {
				p.line(x(k-1), y(vPrev), x(k), y(val), .24, blue)
			}
			if math.Abs(k) >= 200 && val > peak {
				peak = val
				pos = j
			}
			vPrev = val
		}
		for _, sign := range []float64{-1, 1} {
			for k := 200.; k < 384; k += 4 {
				p.line(x(k*sign), y(maskDB(k)), x((k+4)*sign), y(maskDB(k+4)), .43, alert)
			}
		}
		if sum > 0 {
			var left, right int
			for acc := 0.; left < 767 && acc+values[left] < sum*.005; left++ {
				acc += values[left]
			}
			for acc := 0.; right < 767 && acc+values[767-right] < sum*.005; right++ {
				acc += values[767-right]
			}
			spec = f(tr("Полоса 99 %% в окне ±384 кГц ≈ %d кГц. Максимум за ±200 кГц равен %.1f дБ при %+.1f кГц."), 768-left-right, peak, float64(pos)-383.5)
		}
	} else {
		p.box(14, 108, 182, 45, paper)
		p.txt(25, 132, 161, 10, muted, false, tr("Для построения графика нужен канал ПЛИС."))
	}
	p.txt(14, 163, 182, 9, blue, true, spec)
	p.txt(14, 169, 182, 8.4, muted, false, tr("Соседние станции, шум и многолучёвость влияют на полосу и спектр. Маска служит для визуального сравнения."))
	p.txt(14, 181, 176, 11, ink, true, tr("03    Распределение модуляции"))
	limits := []int{0, 25, 50, 75, 100, 151}
	for i, s := range []string{"0-25", "25-50", "50-75", "75-100", tr("от 100")} {
		count := int64(0)
		for _, num := range a.hist[limits[i]:limits[i+1]] {
			count += num
		}
		v := 100 * float64(count) / float64(a.samples)
		x := 14 + float64(i)*37
		col := blue
		if i >= 3 && v > 0 {
			col = alert
		}
		p.txt(x, 189, 33, 8, muted, false, s+tr(" кГц"))
		p.box(x, 192, 32, 1.8, pale)
		if v > 0 {
			p.box(x, 192, 32*v/100, 1.8, col)
		}
		share := f("%.4f %%", v)
		if count > 0 && v < .0001 {
			share = f("< 0.0001 %%  (%d)", count)
		}
		p.txt(x, 200, 34, 10, col, true, share)
	}
	p.txt(14, 206, 182, 8.1, muted, false, tr("Доля отсчётов по модулю. Нижняя граница включена. На первой странице указан строгий порог > 75 кГц."))
	p.box(14, 213, 182, 59, paper)
	p.txt(18, 220, 172, 10, ink, true, tr("Метод и ограничения"))
	reference := tr("с пиковой девиацией 19 кГц. Частоты оценены по внутренней опоре без внешней калибровки.")
	if a.fileRate > 0 {
		reference = tr("с пиковой девиацией 19 кГц. Шкала частот рассчитана по данным файла без внешней калибровки.")
	}
	for i, s := range []string{
		tr("Девиация по MPX без постоянной составляющей. Пики зависят от шума и условий приёма."),
		tr("Мощность MPX рассчитана по среднему квадрату за 60 с с шагом 1 с. За 0 dBr принят тон"),
		reference,
		tr("Спектр усреднён по мощности. Измерение маски на передатчике требует немодулированной"),
		tr("опорной несущей и заданной полосы анализа. Уровень поля и мощность передатчика не измерены."),
		tr("Для заключения требуются поверенные приборы и контрольные измерения по применимой методике."),
	} {
		p.txt(18, 226+float64(i)*5.5, 174, 8.65, ink, false, s)
	}
	p.txt(18, 262, 172, 8.7, blue, true, tr("ГОСТ Р 51741-2001    /    пп. 4.7-4.8, 4.22-4.23, 5.2.3-5.2.4, 6.3.16"))
	p.LinkString(18, 258, 172, 5, "https://meganorm.ru/Data/67/6757.pdf")
	p.txt(18, 268, 172, 8.7, blue, true, tr("МСЭ-R SM.1268-5    /    Мониторинг девиации и мощности MPX"))
	p.LinkString(18, 264, 172, 5, "https://www.itu.int/rec/R-REC-SM.1268-5-201908-I/en")
}
