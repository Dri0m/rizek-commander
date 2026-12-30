package fsbrowser

import (
	"bytes"
	"strings"
	"sync"
	"time"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

const (
	// Syntax lookback gives multi-line constructs above the window a chance to
	// resolve without lexing the whole read range.
	viewerSyntaxLookbackBytes = 8 * 1024
	viewerSyntaxBudget        = 60 * time.Millisecond
	// Files up to this size are lexed once per session; every later window is
	// sliced from those classes. Larger files lex each window with lookback.
	viewerSyntaxWholeFileMax    = 128 * 1024
	viewerSyntaxWholeFileBudget = time.Second
)

type viewerSyntaxState struct {
	once    sync.Once
	classes []uint8
}

func newViewerSyntaxState(language string, totalBytes int64) *viewerSyntaxState {
	if language == "" || totalBytes <= 0 || totalBytes > viewerSyntaxWholeFileMax {
		return nil
	}
	return &viewerSyntaxState{}
}

// viewerSyntaxFileClasses returns per-byte classes for the whole session file,
// lexing it on first use, or nil when the windowed path must be used.
func (b *Browser) viewerSyntaxFileClasses(session viewerSession) []uint8 {
	state := session.Syntax
	if state == nil {
		return nil
	}
	state.once.Do(func() {
		lexer := lexers.Get(session.Language)
		if lexer == nil {
			return
		}
		data, err := b.readViewerSessionRange(session, 0, session.TotalBytes)
		if err != nil || int64(len(data)) != session.TotalBytes {
			return
		}
		classes, lexed := viewerSyntaxClasses(lexer, data, viewerSyntaxWholeFileBudget)
		if lexed == len(data) {
			state.classes = classes
		}
	})
	return state.classes
}

// viewerTextMode picks the default mode for a UTF-8 text sample: syntax when a
// language matches, plain UTF-8 otherwise.
func viewerTextMode(path string, sample []byte) (string, string) {
	language := viewerSyntaxLanguage(path, sample)
	if language == "" {
		return ViewerModeUTF8, ""
	}
	return ViewerModeSyntax, language
}

// viewerSyntaxLanguage returns the chroma lexer name for a viewed text file, or
// "" when no lexer adds anything over plain text.
func viewerSyntaxLanguage(path string, sample []byte) string {
	lexer := lexers.Match(path)
	if lexer == nil && bytes.HasPrefix(sample, []byte("#!")) {
		lexer = lexers.Analyse(string(sample))
	}
	if lexer == nil {
		return ""
	}
	language := lexer.Config().Name
	if strings.EqualFold(language, "plaintext") {
		return ""
	}
	return language
}

// applyViewerSyntaxSpans stores per-row class spans. With fileClasses (whole
// file, from offset 0) rows are sliced from it; otherwise the bytes behind rows
// are tokenized with bounded lookback. data starts at file offset dataOffset
// and must contain every row. Rows whose text was altered by invalid UTF-8
// replacement are left plain.
func applyViewerSyntaxSpans(language string, fileClasses []uint8, data []byte, dataOffset int64, rows []ViewerRow) {
	if language == "" || len(rows) == 0 {
		return
	}
	if fileClasses != nil {
		assignViewerRowSpans(fileClasses, 0, data, dataOffset, rows)
		return
	}
	lexer := lexers.Get(language)
	if lexer == nil {
		return
	}
	first := int(rows[0].Offset - dataOffset)
	last := rows[len(rows)-1]
	end := min(len(data), int(last.Offset-dataOffset)+last.Bytes)
	if first < 0 || first >= end {
		return
	}
	start := max(0, first-viewerSyntaxLookbackBytes)
	if dataOffset+int64(start) > 0 && (start == 0 || data[start-1] != '\n') {
		if index := bytes.IndexByte(data[start:first], '\n'); index >= 0 {
			start += index + 1
		} else {
			start = first
		}
	}

	classes, lexed := viewerSyntaxClasses(lexer, data[start:end], viewerSyntaxBudget)
	if start < first && lexed <= first-start {
		// The budget ran out inside the lookback; color the rows without it.
		start = first
		classes, _ = viewerSyntaxClasses(lexer, data[start:end], viewerSyntaxBudget)
	}
	assignViewerRowSpans(classes, dataOffset+int64(start), data, dataOffset, rows)
}

// assignViewerRowSpans maps classes (starting at file offset classesOffset)
// onto rows whose text matches the source bytes in data.
func assignViewerRowSpans(classes []uint8, classesOffset int64, data []byte, dataOffset int64, rows []ViewerRow) {
	for index := range rows {
		row := &rows[index]
		dataStart := int(row.Offset - dataOffset)
		classStart := row.Offset - classesOffset
		if dataStart < 0 || dataStart+len(row.Text) > len(data) ||
			classStart < 0 || classStart+int64(len(row.Text)) > int64(len(classes)) ||
			string(data[dataStart:dataStart+len(row.Text)]) != row.Text {
			continue
		}
		row.Spans = viewerRowSpans(row.Text, classes[classStart:classStart+int64(len(row.Text))])
	}
}

// viewerSyntaxClasses returns one class index per byte of text and how many
// bytes were lexed. Lexing stops at the time budget; the rest stays plain.
// Delegating lexers (e.g. Svelte) tokenize up front and ignore the budget.
func viewerSyntaxClasses(lexer chroma.Lexer, text []byte, budget time.Duration) ([]uint8, int) {
	classes := make([]uint8, len(text))
	iterator, err := lexer.Tokenise(&chroma.TokeniseOptions{State: "root"}, string(text))
	if err != nil {
		return classes, 0
	}
	deadline := time.Now().Add(budget)
	position := 0
	for token := iterator(); token != chroma.EOF && position < len(text); token = iterator() {
		next := min(len(text), position+len(token.Value))
		if class := viewerSyntaxClass(token.Type); class != viewerSyntaxPlain {
			for index := position; index < next; index++ {
				classes[index] = class
			}
		}
		position = next
		if time.Now().After(deadline) {
			break
		}
	}
	return classes, position
}

func viewerRowSpans(text string, classes []uint8) []ViewerTextSpan {
	var spans []ViewerTextSpan
	unit := 0
	for index, char := range text {
		width := 1
		if char >= 0x10000 {
			width = 2
		}
		class := classes[index]
		if class != viewerSyntaxPlain {
			name := viewerSyntaxClassNames[class]
			if count := len(spans); count > 0 && spans[count-1].End == unit && spans[count-1].Class == name {
				spans[count-1].End += width
			} else {
				spans = append(spans, ViewerTextSpan{Start: unit, End: unit + width, Class: name})
			}
		}
		unit += width
	}
	return spans
}

const (
	viewerSyntaxPlain uint8 = iota
	viewerSyntaxKeyword
	viewerSyntaxType
	viewerSyntaxBuiltin
	viewerSyntaxFunction
	viewerSyntaxConstant
	viewerSyntaxVariable
	viewerSyntaxTag
	viewerSyntaxAttribute
	viewerSyntaxString
	viewerSyntaxEscape
	viewerSyntaxNumber
	viewerSyntaxComment
	viewerSyntaxMeta
	viewerSyntaxInserted
	viewerSyntaxDeleted
	viewerSyntaxHeading
	viewerSyntaxSubheading
	viewerSyntaxEmph
	viewerSyntaxStrong
)

// viewerSyntaxClassNames is indexed by the class constants above and must stay
// in sync with the frontend viewer-syntax-* styles.
var viewerSyntaxClassNames = [...]string{
	viewerSyntaxPlain:      "",
	viewerSyntaxKeyword:    "keyword",
	viewerSyntaxType:       "type",
	viewerSyntaxBuiltin:    "builtin",
	viewerSyntaxFunction:   "function",
	viewerSyntaxConstant:   "constant",
	viewerSyntaxVariable:   "variable",
	viewerSyntaxTag:        "tag",
	viewerSyntaxAttribute:  "attribute",
	viewerSyntaxString:     "string",
	viewerSyntaxEscape:     "escape",
	viewerSyntaxNumber:     "number",
	viewerSyntaxComment:    "comment",
	viewerSyntaxMeta:       "meta",
	viewerSyntaxInserted:   "inserted",
	viewerSyntaxDeleted:    "deleted",
	viewerSyntaxHeading:    "heading",
	viewerSyntaxSubheading: "subheading",
	viewerSyntaxEmph:       "emph",
	viewerSyntaxStrong:     "strong",
}

func viewerSyntaxClass(tokenType chroma.TokenType) uint8 {
	switch {
	case tokenType == chroma.KeywordType || tokenType == chroma.NameClass || tokenType == chroma.NameException:
		return viewerSyntaxType
	case tokenType == chroma.KeywordConstant || tokenType == chroma.NameConstant:
		return viewerSyntaxConstant
	case tokenType.InCategory(chroma.Keyword) || tokenType == chroma.OperatorWord:
		return viewerSyntaxKeyword
	case tokenType == chroma.NameBuiltin || tokenType == chroma.NameBuiltinPseudo:
		return viewerSyntaxBuiltin
	case tokenType == chroma.NameFunction || tokenType == chroma.NameFunctionMagic:
		return viewerSyntaxFunction
	case tokenType.InSubCategory(chroma.NameVariable):
		return viewerSyntaxVariable
	case tokenType == chroma.NameTag:
		return viewerSyntaxTag
	case tokenType == chroma.NameAttribute:
		return viewerSyntaxAttribute
	case tokenType == chroma.NameDecorator || tokenType == chroma.CommentPreproc ||
		tokenType == chroma.CommentPreprocFile || tokenType == chroma.GenericPrompt:
		return viewerSyntaxMeta
	case tokenType == chroma.LiteralStringEscape || tokenType == chroma.LiteralStringInterpol ||
		tokenType == chroma.NameEntity:
		return viewerSyntaxEscape
	case tokenType == chroma.LiteralStringDoc || tokenType.InCategory(chroma.Comment):
		return viewerSyntaxComment
	case tokenType.InSubCategory(chroma.LiteralString):
		return viewerSyntaxString
	case tokenType.InSubCategory(chroma.LiteralNumber) || tokenType == chroma.LiteralDate:
		return viewerSyntaxNumber
	case tokenType == chroma.GenericInserted:
		return viewerSyntaxInserted
	case tokenType == chroma.GenericDeleted:
		return viewerSyntaxDeleted
	case tokenType == chroma.GenericHeading:
		return viewerSyntaxHeading
	case tokenType == chroma.GenericSubheading:
		return viewerSyntaxSubheading
	case tokenType == chroma.GenericEmph:
		return viewerSyntaxEmph
	case tokenType == chroma.GenericStrong:
		return viewerSyntaxStrong
	}
	return viewerSyntaxPlain
}
