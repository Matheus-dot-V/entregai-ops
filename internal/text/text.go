// Package text normaliza texto em português, faz busca aproximada e extrai
// valores monetários, quantidades e indicadores de PIX/URL/telefone.
// Dinheiro extraído é sempre convertido para centavos inteiros.
package text

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Normalize devolve minúsculas sem acentos, sem controles/bidi, com pontuação
// convertida em espaço e espaços colapsados.
func Normalize(s string) string {
	s = norm.NFD.String(s)
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue // acento
		}
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			continue
		}
		r = unicode.ToLower(r)
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Tokens devolve os tokens normalizados, removendo palavras vazias comuns.
func Tokens(s string) []string {
	stop := map[string]bool{
		"a": true, "o": true, "as": true, "os": true, "de": true, "da": true,
		"do": true, "das": true, "dos": true, "um": true, "uma": true,
		"uns": true, "umas": true, "com": true, "e": true, "por": true,
		"para": true, "pra": true, "no": true, "na": true, "em": true,
		"me": true, "favor": true, "quero": true, "queria": true,
	}
	fields := strings.Fields(Normalize(s))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if !stop[f] {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return fields
	}
	return out
}

// Levenshtein calcula a distância de edição entre duas strings.
func Levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := 0; j <= len(br); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			cur[j] = min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(br)]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

// Similarity devolve 0..1 entre duas strings normalizadas.
func Similarity(a, b string) float64 {
	a, b = Normalize(a), Normalize(b)
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	at, bt := strings.Fields(a), strings.Fields(b)
	if len(at) > 0 && len(bt) > 0 {
		// Se todos os tokens de um lado aparecem no outro, é uma boa
		// correspondência (ex.: "pizza calabresa" em "pizza grande calabresa").
		if containsAll(at, bt) || containsAll(bt, at) {
			return 0.92
		}
		inter := 0
		for _, x := range at {
			for _, y := range bt {
				if x == y {
					inter++
					break
				}
			}
		}
		jaccard := float64(inter) / float64(len(at)+len(bt)-inter)
		if jaccard > 0 {
			return 0.5 + 0.4*jaccard
		}
	}
	d := Levenshtein(a, b)
	maxLen := len([]rune(a))
	if len([]rune(b)) > maxLen {
		maxLen = len([]rune(b))
	}
	sim := 1 - float64(d)/float64(maxLen)
	if d > 2 && maxLen > 4 {
		sim *= 0.8
	}
	if sim < 0 {
		return 0
	}
	return sim
}

func containsAll(needles, haystack []string) bool {
	for _, n := range needles {
		found := false
		for _, h := range haystack {
			if n == h {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Candidate é um item pesquisável.
type Candidate struct {
	ID    int64
	Terms []string
}

// Match é o resultado de uma busca.
type Match struct {
	ID    int64
	Score float64
}

// Search pontua candidatos contra a consulta e devolve os melhores.
func Search(query string, candidates []Candidate) []Match {
	q := Normalize(query)
	if q == "" {
		return nil
	}
	matches := make([]Match, 0, len(candidates))
	for _, c := range candidates {
		best := 0.0
		for _, term := range c.Terms {
			s := Similarity(q, term)
			if strings.Contains(Normalize(term), q) || strings.Contains(q, Normalize(term)) {
				if len([]rune(q)) >= 3 {
					s = maxf(s, 0.9)
				}
			}
			if s > best {
				best = s
			}
		}
		if best >= 0.55 {
			matches = append(matches, Match{ID: c.ID, Score: best})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].Score == matches[j].Score {
			return matches[i].ID < matches[j].ID
		}
		return matches[i].Score > matches[j].Score
	})
	return matches
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

var currencyRE = regexp.MustCompile(`(?i)R\$\s*([0-9][0-9\.\s]*(?:,[0-9]{1,2})?)`)
var reaisRE = regexp.MustCompile(`(?i)([0-9]+(?:[.,][0-9]{1,2})?)\s*(?:reais|real)\b`)
var looseMoneyRE = regexp.MustCompile(`\b([0-9]{1,4},[0-9]{2})\b`)

// ParseBRL converte texto monetário em centavos. Devolve ok=false se inválido.
func ParseBRL(raw string) (int64, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	s = strings.ReplaceAll(s, "r$", "")
	s = strings.ReplaceAll(s, "reais", "")
	s = strings.ReplaceAll(s, "real", "")
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return 0, false
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")

	lastComma := strings.LastIndex(s, ",")
	lastDot := strings.LastIndex(s, ".")
	var whole, frac string
	switch {
	case lastComma >= 0 && lastDot >= 0:
		if lastComma > lastDot {
			whole = s[:lastComma]
			frac = s[lastComma+1:]
			whole = strings.ReplaceAll(whole, ".", "")
		} else {
			whole = s[:lastDot]
			frac = s[lastDot+1:]
			whole = strings.ReplaceAll(whole, ",", "")
		}
	case lastComma >= 0:
		whole = strings.ReplaceAll(s[:lastComma], ".", "")
		frac = s[lastComma+1:]
	case lastDot >= 0:
		after := s[lastDot+1:]
		if len(after) == 1 || len(after) == 2 {
			whole = s[:lastDot]
			frac = after
		} else {
			whole = strings.ReplaceAll(s, ".", "")
			frac = "0"
		}
	default:
		whole = s
		frac = "0"
	}
	if whole == "" {
		whole = "0"
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, false
	}
	if len(frac) == 0 {
		frac = "0"
	}
	if len(frac) > 2 {
		frac = frac[:2]
	}
	for len(frac) < 2 {
		frac += "0"
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, false
	}
	cents := w*100 + f
	if neg {
		cents = -cents
	}
	return cents, true
}

// ExtractMoney devolve todos os valores monetários explícitos do texto, em
// centavos, sem repetição. Valores soltos "12,50" também são extraídos para
// que o guard de saída não deixe passar preço inventado sem "R$".
func ExtractMoney(s string) []int64 {
	seen := map[int64]bool{}
	var out []int64
	add := func(v int64) {
		if v > 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for _, m := range currencyRE.FindAllStringSubmatch(s, -1) {
		if v, ok := ParseBRL(m[1]); ok {
			add(v)
		}
	}
	for _, m := range reaisRE.FindAllStringSubmatch(s, -1) {
		if v, ok := ParseBRL(m[1]); ok {
			add(v)
		}
	}
	for _, m := range looseMoneyRE.FindAllStringSubmatch(s, -1) {
		if v, ok := ParseBRL(m[1]); ok {
			add(v)
		}
	}
	return out
}

var numberWords = map[string]int{
	"um": 1, "uma": 1, "dois": 2, "duas": 2, "tres": 3, "quatro": 4,
	"cinco": 5, "seis": 6, "sete": 7, "oito": 8, "nove": 9, "dez": 10,
	"onze": 11, "doze": 12, "treze": 13, "quatorze": 14, "catorze": 14,
	"quinze": 15, "dezesseis": 16, "dezessete": 17, "dezoito": 18,
	"dezenove": 19, "vinte": 20,
}

// ParseQuantity extrai a primeira quantidade explícita do texto.
// Se não houver, devolve 1.
func ParseQuantity(s string) int {
	norm := Normalize(s)
	fields := strings.Fields(norm)
	for i, f := range fields {
		if n, err := strconv.Atoi(f); err == nil {
			if n >= 1 && n <= 50 {
				return n
			}
		}
		if n, ok := numberWords[f]; ok && i < 5 {
			return n
		}
	}
	return 1
}

var urlRE = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"']+`)
var emailRE = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
var phoneRE = regexp.MustCompile(`(?:\+?55[\s.\-]?)?\(?\d{2}\)?[\s.\-]?\d{4,5}[\s.\-]?\d{4}`)
var longTokenRE = regexp.MustCompile(`(?i)\b[a-z0-9]{20,}\b`)
var uuidRE = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)

// ExtractURLs devolve URLs presentes no texto.
func ExtractURLs(s string) []string { return urlRE.FindAllString(s, -1) }

// ExtractEmails devolve e-mails presentes no texto.
func ExtractEmails(s string) []string { return emailRE.FindAllString(s, -1) }

// ExtractPhones devolve telefones plausíveis presentes no texto.
func ExtractPhones(s string) []string { return phoneRE.FindAllString(s, -1) }

// ExtractPIXLike devolve candidatos que parecem chave PIX aleatória,
// telefone, e-mail, URL ou UUID. O guard decide o que é permitido.
func ExtractPIXLike(s string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[strings.ToLower(v)] {
			seen[strings.ToLower(v)] = true
			out = append(out, v)
		}
	}
	for _, v := range ExtractEmails(s) {
		add(v)
	}
	for _, v := range ExtractURLs(s) {
		add(v)
	}
	for _, v := range ExtractPhones(s) {
		add(v)
	}
	for _, v := range longTokenRE.FindAllString(s, -1) {
		add(v)
	}
	for _, v := range uuidRE.FindAllString(s, -1) {
		add(v)
	}
	return out
}

// SimilarityScore expõe a similaridade para testes e depuração.
func SimilarityScore(a, b string) float64 { return Similarity(a, b) }
