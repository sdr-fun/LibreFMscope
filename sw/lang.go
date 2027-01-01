package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

type language bool

const (
	ru language = false
	en language = true
)

func requestLang(r *http.Request) language { return language(r.URL.Query().Get("lang") == "en") }
func (l language) code() string {
	if l == en {
		return "en"
	}
	return "ru"
}

//go:embed web/en.json
var enData []byte
var catalog struct {
	Web, Report, Labels, Notices map[string]string
}

func init() {
	if e := json.Unmarshal(enData, &catalog); e != nil {
		panic(e)
	}
}
func (l language) text(key string) string {
	if l == en {
		if v, ok := catalog.Report[key]; ok {
			return v
		}
	}
	return key
}

// Only localize embedded static templates, never a station name, RDS field or user text.
// Longer, mixed-language labels take precedence over individual words.
var russianLabel = regexp.MustCompile(`[А-Яа-яЁё]+(?:[ \-]+[А-Яа-яЁё]+)*`)

func englishAsset(source []byte) []byte {
	var keys []string
	for k := range catalog.Labels {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	var pairs []string
	for _, key := range keys {
		pairs = append(pairs, key, catalog.Labels[key])
	}
	s := strings.NewReplacer(pairs...).Replace(string(source))
	s = russianLabel.ReplaceAllStringFunc(s, func(key string) string {
		if v, ok := catalog.Web[key]; ok {
			return v
		}
		return key
	})
	s = strings.ReplaceAll(s, `<html lang="ru">`, `<html lang="en">`)
	s = strings.ReplaceAll(s, `src="/live.js"`, `src="/live.js?lang=en"`)
	notices, _ := json.Marshal(catalog.Notices)
	s = strings.Replace(s, "/*NOTICES*/{}", string(notices), 1)
	return []byte(s)
}
