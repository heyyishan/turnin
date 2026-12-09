package worker

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"turnin/internal/models"
)

type Token struct {
	Value      string
	Start, End int
}
type Fingerprint struct {
	Hash       uint64
	Start, End int
	Key        string
}
type Match struct{ LeftStart, LeftEnd, RightStart, RightEnd int }

var lexer = regexp.MustCompile("(?s)/\\*.*?\\*/|//[^\\n]*|#[^\\n]*|\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|[A-Za-z_][A-Za-z_0-9]*|[0-9]+(?:\\.[0-9]+)?|[^\\s]")
var words = regexp.MustCompile("[\\p{L}\\p{N}]+")
var keyword = map[string]bool{"if": true, "else": true, "return": true, "for": true, "while": true, "switch": true, "case": true, "break": true, "continue": true, "func": true, "def": true, "class": true, "int": true, "float": true, "double": true, "void": true, "bool": true, "let": true, "const": true, "var": true, "import": true, "package": true, "struct": true, "public": true, "private": true, "new": true, "try": true, "catch": true, "throw": true, "true": true, "false": true, "nil": true, "null": true}

func tokenize(src string, code bool) []Token {
	re := words
	if code {
		re = lexer
	}
	out := make([]Token, 0)
	for _, m := range re.FindAllStringIndex(src, -1) {
		v := src[m[0]:m[1]]
		if code {
			if strings.HasPrefix(v, "//") || strings.HasPrefix(v, "/*") || strings.HasPrefix(v, "#") {
				continue
			}
			if v[0] == '"' || v[0] == '\'' || (v[0] >= '0' && v[0] <= '9') {
				v = "LIT"
			} else if (v[0] >= 'a' && v[0] <= 'z' || v[0] >= 'A' && v[0] <= 'Z' || v[0] == '_') && !keyword[v] {
				v = "ID"
			}
		} else {
			v = strings.ToLower(v)
		}
		out = append(out, Token{v, m[0], m[1]})
	}
	return out
}
func fingerprint(ts []Token, k, w int) []Fingerprint {
	if len(ts) < k {
		return nil
	}
	all := make([]Fingerprint, 0, len(ts)-k+1)
	for i := 0; i+k <= len(ts); i++ {
		vals := make([]string, k)
		for j := range vals {
			vals[j] = ts[i+j].Value
		}
		key := strings.Join(vals, "\x00")
		h := fnv.New64a()
		_, _ = h.Write([]byte(key))
		all = append(all, Fingerprint{h.Sum64(), ts[i].Start, ts[i+k-1].End, key})
	}
	if w > len(all) {
		w = len(all)
	}
	out := make([]Fingerprint, 0)
	last := -1
	for i := 0; i+w <= len(all); i++ {
		min := i
		for j := i; j < i+w; j++ {
			if all[j].Hash <= all[min].Hash {
				min = j
			}
		}
		if min != last {
			out = append(out, all[min])
			last = min
		}
	}
	return out
}
func compare(a, b []Fingerprint) (float64, []Match) {
	x := map[string]Fingerprint{}
	y := map[string]Fingerprint{}
	for _, f := range a {
		x[f.Key] = f
	}
	for _, f := range b {
		y[f.Key] = f
	}
	matches := []Match{}
	n := 0
	for key, l := range x {
		if r, ok := y[key]; ok {
			n++
			if len(matches) < 100 {
				matches = append(matches, Match{l.Start, l.End, r.Start, r.End})
			}
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].LeftStart < matches[j].LeftStart })
	union := len(x) + len(y) - n
	if union == 0 {
		return 0, matches
	}
	return float64(n) * 100 / float64(union), matches
}
func readFingerprint(dir, file string) ([]Fingerprint, error) {
	ext := strings.ToLower(filepath.Ext(file))
	code := false
	switch ext {
	case ".go", ".py", ".cpp", ".java":
		code = true
	case ".txt", ".md":
	default:
		return nil, fmt.Errorf("unsupported extraction format %s", ext)
	}
	path := filepath.Join(dir, filepath.Base(file))
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > 1<<20 {
		return nil, fmt.Errorf("similarity input exceeds 1 MiB extraction limit")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) > 1<<20 || !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		return nil, fmt.Errorf("not valid bounded UTF-8 text")
	}
	tokens := tokenize(string(data), code)
	if len(tokens) > 50000 {
		return nil, fmt.Errorf("similarity input exceeds token limit")
	}
	return fingerprint(tokens, 5, 4), nil
}
func (s *Scanner) scanEvidence(id uuid.UUID) (float64, error) {
	var sub models.Submission
	if err := s.db.Preload("Assignment").First(&sub, "id = ?", id).Error; err != nil {
		return 0, err
	}
	if sub.Assignment == nil {
		return 0, fmt.Errorf("missing assignment")
	}
	fp, err := readFingerprint(s.uploadDir, sub.FileURL)
	if err != nil {
		return 0, err
	}
	raw, err := json.Marshal(fp)
	if err != nil {
		return 0, err
	}
	var others []models.Submission
	if err = s.db.Where("id <> ? AND assignment_id IN (?)", id, s.db.Model(&models.Assignment{}).Select("id").Where("course_id = ?", sub.Assignment.CourseID)).Find(&others).Error; err != nil {
		return 0, err
	}
	best := 0.0
	evidence := []models.SimilarityEvidence{}
	for _, o := range others {
		// Read every candidate's immutable input, even when it has not been scanned yet.
		var other []Fingerprint
		var saved models.FingerprintRecord
		if s.db.First(&saved, "submission_id = ?", o.ID).Error != nil || json.Unmarshal([]byte(saved.Fingerprints), &other) != nil {
			other, err = readFingerprint(s.uploadDir, o.FileURL)
			if err != nil {
				continue
			}
		}
		score, matches := compare(fp, other)
		if score > best {
			best = score
		}
		if score > 0 {
			data, _ := json.Marshal(matches)
			evidence = append(evidence, models.SimilarityEvidence{SubmissionID: id, OtherID: o.ID, Score: score, Matches: string(data)})
		}
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&models.FingerprintRecord{SubmissionID: id, Fingerprints: string(raw)}).Error; err != nil {
			return err
		}
		if err := tx.Where("submission_id = ?", id).Delete(&models.SimilarityEvidence{}).Error; err != nil {
			return err
		}
		if len(evidence) > 0 {
			return tx.Create(&evidence).Error
		}
		return nil
	})
	return best, err
}
