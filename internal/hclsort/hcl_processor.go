package hclsort

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

const dataBlockType = "data"

// oneNewline is a single-newline separator. Returns a fresh token each
// call: hclwrite.Format mutates spacing in place, and a shared token
// would leak state across insertion points.
func oneNewline() hclwrite.Tokens {
	return hclwrite.Tokens{
		{Type: hclsyntax.TokenNewline, Bytes: []byte{'\n'}},
	}
}

// noSeparator is an empty gap: no padding before the first item or
// after the last.
func noSeparator() hclwrite.Tokens {
	return hclwrite.Tokens{}
}

// ParseHCLContent parses the HCL source byte slice using hclwrite.
func ParseHCLContent(
	src []byte,
	filename string,
) (*hclwrite.File, error) {
	file, diags := hclwrite.ParseConfig(
		src,
		filename,
		hcl.Pos{Line: 1, Column: 1},
	)
	if diags.HasErrors() {
		return nil, fmt.Errorf(
			"error parsing HCL content from '%s': %w",
			filename,
			diags,
		)
	}
	return file, nil
}

// sortItem is an attribute or block being reordered: key is the sort
// key, toks is its own tokens (e.g. from Attribute.BuildTokens).
type sortItem struct {
	key        string
	toks       hclwrite.Tokens
	dataLabels []string
}

// reorderBodyAttributes sorts body's attributes by name, preserving any
// token not owned by one (e.g. a comment set off by a blank line).
func reorderBodyAttributes(body *hclwrite.Body) {
	attrs := body.Attributes()
	if len(attrs) == 0 {
		return
	}

	opening, full, ok := splitOpeningLine(body.BuildTokens(nil))
	if !ok {
		return // single-line block: at most one attribute, nothing to sort
	}

	items := make([]sortItem, 0, len(attrs))
	for name, attr := range attrs {
		items = append(items, sortItem{key: name, toks: trimOpeningLine(attr.BuildTokens(nil), opening)})
	}

	// Attached comments can define sections here, unlike in
	// ProcessAndSortBlocks: every attribute in a locals block is equally
	// reorderable, so "# Database" above db_endpoint safely reads as a
	// group label rather than a description of db_endpoint alone.
	sorted := rewriteTokensPreservingGaps(full, items, oneNewline(), noSeparator(), noSeparator(), true)
	body.Clear()
	body.AppendUnstructuredTokens(joinOpeningLine(opening, sorted))
}

// splitOpeningLine splits the comments on the line of a body's opening brace
// (`locals { # note`) from the rest, which then starts with a newline. They
// belong to the brace, but hclwrite attaches a `#` or `//` one to the item on
// the next line. It reports false for a single-line block (`locals { a = 1 }`).
func splitOpeningLine(full hclwrite.Tokens) (hclwrite.Tokens, hclwrite.Tokens, bool) {
	for i, t := range full {
		switch {
		case t.Type == hclsyntax.TokenNewline:
			return full[:i], full[i:], true
		case t.Type != hclsyntax.TokenComment:
			return nil, full, false
		case endsInNewline(t):
			return full[:i+1], append(oneNewline(), full[i+1:]...), true
		}
	}
	return nil, full, false
}

// trimOpeningLine removes the comments in opening from the start of an
// item's toks.
func trimOpeningLine(toks, opening hclwrite.Tokens) hclwrite.Tokens {
	for len(toks) > 0 && slices.Contains(opening, toks[0]) {
		toks = toks[1:]
	}
	return toks
}

// joinOpeningLine is the reverse of splitOpeningLine. It also puts back the
// newline after the brace if that moved away with the first item.
func joinOpeningLine(opening, rest hclwrite.Tokens) hclwrite.Tokens {
	if len(rest) == 0 || rest[0].Type != hclsyntax.TokenNewline {
		rest = append(oneNewline(), rest...)
	}
	if len(opening) > 0 && endsInNewline(opening[len(opening)-1]) {
		rest = rest[1:]
	}
	return append(slices.Clone(opening), rest...)
}

// splitLeadComment splits toks' directly attached lead comment (hclwrite
// attaches one when it touches the following item with no blank line)
// from the rest.
func splitLeadComment(toks hclwrite.Tokens) (hclwrite.Tokens, hclwrite.Tokens) {
	idx := 0
	for idx < len(toks) && toks[idx].Type == hclsyntax.TokenComment {
		idx++
	}
	return toks[:idx], toks[idx:]
}

// rewriteBodyPreservingGaps replaces body's contents with items sorted
// by key, preserving every comment currently in body.
//
// HCL attaches a comment to exactly one item, but authors often use one
// to label a whole group (a "section banner"). To avoid reattaching a
// banner to whichever item happens to sort first, items are grouped
// into sections at each comment boundary and sorted only within a
// section; sections keep their source order. A boundary is a floating
// comment, or — if ownCommentIsBoundary — an item's own attached
// comment, which is only safe to treat that way when every item is
// equally reorderable (see ProcessAndSortBlocks for the counterexample).
// A section of one item is just an ordinary attached comment, not a
// group, so it's merged with an adjacent one-item section and stays
// free to reorder against it.
//
// A comment-free gap is replaced by leading/between (tfsort's existing
// spacing convention) rather than preserved verbatim, so reordering
// can't drift blank-line formatting. A gap with a comment is kept, with
// runs of blank lines capped at one.
//
// Item tokens must be slices of full's tokens, matched by *Token identity.
func rewriteBodyPreservingGaps(
	body *hclwrite.Body,
	items []sortItem,
	leading, between, trailing hclwrite.Tokens,
	ownCommentIsBoundary bool,
) {
	if len(items) == 0 {
		return
	}
	full := body.BuildTokens(nil)
	rewritten := rewriteTokensPreservingGaps(full, items, leading, between, trailing, ownCommentIsBoundary)
	body.Clear()
	body.AppendUnstructuredTokens(rewritten)
}

func rewriteTokensPreservingGaps(
	full hclwrite.Tokens,
	items []sortItem,
	leading, between, trailing hclwrite.Tokens,
	ownCommentIsBoundary bool,
) hclwrite.Tokens {
	if len(items) == 0 {
		return full
	}

	g := computeItemGaps(full, items, trailing, ownCommentIsBoundary)
	finals := partitionIntoSections(g)

	var rewritten hclwrite.Tokens
	for si, fs := range finals {
		rewritten = emitSection(rewritten, items, g, fs, si, leading, between)
	}
	if len(g.trailingGap) > 0 {
		rewritten = append(rewritten, g.trailingGap...)
	}
	return rewritten
}

// itemGaps holds each item's source-order position and the raw gap
// material immediately preceding it, indexed by position in items.
type itemGaps struct {
	selfToks    []hclwrite.Tokens // item's own substantive content
	ownLead     []hclwrite.Tokens // item's own directly attached comment, if split out
	rawPre      []hclwrite.Tokens // true external gap before the item (empty for sourceOrder[0])
	rawLeading  hclwrite.Tokens   // true external gap before sourceOrder[0]
	trailingGap hclwrite.Tokens   // gap after the last item in source order
	sourceOrder []int             // item indices, ordered by position in the source
}

// personalGap is everything that precedes item i and belongs to it
// alone: the true external gap, plus its own attached comment.
func (g *itemGaps) personalGap(i int) hclwrite.Tokens {
	return append(append(hclwrite.Tokens{}, g.rawPre[i]...), g.ownLead[i]...)
}

// computeItemGaps splits each item's attached comment from its content
// (if ownCommentIsBoundary), then computes source-order position and
// preceding gap per item. Position lookups use each item's *original*
// first token, so an item's own comment is never folded into the gap
// before it.
func computeItemGaps(
	full hclwrite.Tokens,
	items []sortItem,
	trailing hclwrite.Tokens,
	ownCommentIsBoundary bool,
) *itemGaps {
	g := &itemGaps{
		selfToks: make([]hclwrite.Tokens, len(items)),
		ownLead:  make([]hclwrite.Tokens, len(items)),
		rawPre:   make([]hclwrite.Tokens, len(items)),
	}

	firstTok := make([]*hclwrite.Token, len(items))
	for i, it := range items {
		firstTok[i] = it.toks[0]
		if ownCommentIsBoundary {
			g.ownLead[i], g.selfToks[i] = splitLeadComment(it.toks)
		} else {
			g.selfToks[i] = it.toks
		}
	}

	pos := make(map[*hclwrite.Token]int, len(full))
	for i, t := range full {
		pos[t] = i
	}

	g.sourceOrder = make([]int, len(items))
	for i := range g.sourceOrder {
		g.sourceOrder[i] = i
	}
	slices.SortFunc(g.sourceOrder, func(a, b int) int {
		return cmp.Compare(pos[firstTok[a]], pos[firstTok[b]])
	})

	cursor := 0
	for n, i := range g.sourceOrder {
		start := pos[firstTok[i]]
		gap := full[cursor:start]
		if n == 0 {
			g.rawLeading = gap
		} else {
			g.rawPre[i] = gap
		}
		cursor = start + len(items[i].toks)
	}
	g.trailingGap = normalizeGap(full[cursor:], trailing)

	return g
}

// finalSection is a contiguous run of same-section items. section0Solo
// marks whether items[0] only leads the section via the solo-merge
// below, rather than genuinely heading a group.
type finalSection struct {
	items        []int
	section0Solo bool
}

// partitionIntoSections groups g's items into sections at comment
// boundaries, then merges any adjacent one-member sections back
// together (see rewriteBodyPreservingGaps).
func partitionIntoSections(g *itemGaps) []finalSection {
	var sections [][]int
	for n, i := range g.sourceOrder {
		if n == 0 || gapHasComment(g.rawPre[i]) || len(g.ownLead[i]) > 0 {
			sections = append(sections, []int{i})
		} else {
			last := len(sections) - 1
			sections[last] = append(sections[last], i)
		}
	}

	wasSolo := make([]bool, len(sections))
	for i, sec := range sections {
		wasSolo[i] = len(sec) == 1
	}

	var finals []finalSection
	for i, sec := range sections {
		if i > 0 && wasSolo[i] && wasSolo[i-1] {
			last := &finals[len(finals)-1]
			last.items = append(last.items, sec...)
			continue
		}
		finals = append(finals, finalSection{items: sec, section0Solo: wasSolo[i]})
	}
	return finals
}

// emitSection sorts fs's items by key and appends them with their gaps.
// si == 0 uses the token list's true leading gap instead of fs.items[0]'s
// own, since only the first section is anchored to it.
func emitSection(
	out hclwrite.Tokens,
	items []sortItem,
	g *itemGaps,
	fs finalSection,
	si int,
	leading, between hclwrite.Tokens,
) hclwrite.Tokens {
	section := fs.items
	target := append([]int(nil), section...)
	slices.SortFunc(target, func(a, b int) int {
		return cmp.Compare(items[a].key, items[b].key)
	})
	sortDataSlots(target, items)

	trueLeading := g.rawPre[section[0]]
	if si == 0 {
		trueLeading = g.rawLeading
	}

	displaced := target[0] != section[0]
	// section[0]'s leading gap (trueLeading plus its own comment) is a
	// real banner — fold it into the anchored gap — unless it only
	// leads a solo-merged section and lost the sort to another item;
	// then every bit of it, floating comment included, is personal and
	// must follow its own item instead of staying pinned at the top.
	foldOwnLeadIntoBanner := !displaced || !fs.section0Solo

	var banner hclwrite.Tokens
	if foldOwnLeadIntoBanner {
		banner = append(banner, trueLeading...)
		banner = append(banner, g.ownLead[section[0]]...)
	}
	if displaced {
		banner = append(banner, g.personalGap(target[0])...)
	}
	sectionLeadingGap := normalizeGap(banner, leading)

	if len(sectionLeadingGap) > 0 {
		out = append(out, sectionLeadingGap...)
	}
	out = append(out, g.selfToks[target[0]]...)
	for k := 1; k < len(target); k++ {
		idx := target[k]
		var gapContent hclwrite.Tokens
		if idx == section[0] {
			// Already in the banner above when foldOwnLeadIntoBanner;
			// otherwise none of it — trueLeading included — has been
			// emitted yet, so it all follows the item here instead.
			if !foldOwnLeadIntoBanner {
				gapContent = append(gapContent, trueLeading...)
				gapContent = append(gapContent, g.ownLead[idx]...)
			}
		} else {
			gapContent = append(gapContent, g.rawPre[idx]...)
			gapContent = append(gapContent, g.ownLead[idx]...)
		}
		pre := normalizeGap(gapContent, between)
		if len(pre) > 0 {
			out = append(out, pre...)
		}
		out = append(out, g.selfToks[idx]...)
	}
	return out
}

// sortDataSlots reorders data blocks within their slots in the section.
func sortDataSlots(target []int, items []sortItem) {
	var data []int
	for _, i := range target {
		if items[i].dataLabels != nil {
			data = append(data, i)
		}
	}
	if len(data) <= 1 {
		return
	}
	slices.SortStableFunc(data, func(a, b int) int {
		return slices.Compare(items[a].dataLabels, items[b].dataLabels)
	})
	next := 0
	for slot, i := range target {
		if items[i].dataLabels != nil {
			target[slot] = data[next]
			next++
		}
	}
}

// gapHasComment reports whether gap contains a comment token.
func gapHasComment(gap hclwrite.Tokens) bool {
	for _, t := range gap {
		if t.Type == hclsyntax.TokenComment {
			return true
		}
	}
	return false
}

// normalizeGap collapses runs of blank lines in gap to one, if gap has
// a comment worth keeping. A comment-free gap is pure whitespace, so
// it's replaced by separator instead — keeps reordering from drifting
// blank-line formatting.
func normalizeGap(gap hclwrite.Tokens, separator hclwrite.Tokens) hclwrite.Tokens {
	if !gapHasComment(gap) {
		return cloneTokens(separator) // fresh copy: see cloneTokens
	}

	out := make(hclwrite.Tokens, 0, len(gap))
	blankRun := 0
	for _, t := range gap {
		switch {
		case t.Type == hclsyntax.TokenNewline:
			blankRun++
			if blankRun > 1 {
				continue
			}
		case t.Type == hclsyntax.TokenComment && endsInNewline(t):
			// # and // comments include their own terminating newline.
			blankRun = 0
		default:
			// /* */ comments don't end their own line, so the next
			// newline just terminates the comment, not a blank line.
			blankRun = -1
		}
		out = append(out, t)
	}
	return out
}

// endsInNewline reports whether t's bytes end in a newline: true for #
// and // comments, false for /* */ ones.
func endsInNewline(t *hclwrite.Token) bool {
	return len(t.Bytes) > 0 && t.Bytes[len(t.Bytes)-1] == '\n'
}

// cloneTokens deep-copies toks so the result shares no *Token with it.
// hclwrite.Format mutates a token's spacing in place, so the same
// separator inserted at multiple points must not share token identity.
func cloneTokens(toks hclwrite.Tokens) hclwrite.Tokens {
	if len(toks) == 0 {
		return nil
	}
	out := make(hclwrite.Tokens, len(toks))
	for i, t := range toks {
		cp := *t
		out[i] = &cp
	}
	return out
}

// sortRequiredProvidersInBlock sorts the entries in any required_providers block.
func sortRequiredProvidersInBlock(block *hclwrite.Block) {
	for _, b := range block.Body().Blocks() {
		if b.Type() != "required_providers" {
			continue
		}
		reorderBodyAttributes(b.Body())
	}
}

// sortLocalsBlock sorts the top‐level assignments in a locals block, and
// the entries of the maps assigned there down to depth (1: none, 0: all).
func sortLocalsBlock(block *hclwrite.Block, depth int) {
	body := block.Body()
	for name, attr := range body.Attributes() {
		// depth-1 is -1 for "all levels", which never counts down to 0.
		if sorted, changed := sortMapTokens(attr.Expr().BuildTokens(nil), depth-1); changed {
			body.SetAttributeRaw(name, sorted)
		}
	}
	reorderBodyAttributes(body)
}

// mapEntry is one `key = value` line group of a multi-line object
// expression; the indices point into the tokens between its braces.
type mapEntry struct {
	key              string
	start, end       int // end is past the terminating newline
	valStart, valEnd int // a nested `{ ... }` value; empty for anything else
}

// nestingDelta is how t changes the bracket/template nesting depth.
func nestingDelta(t hclsyntax.TokenType) int {
	switch t {
	case hclsyntax.TokenOBrace, hclsyntax.TokenOBrack, hclsyntax.TokenOParen,
		hclsyntax.TokenOQuote, hclsyntax.TokenOHeredoc,
		hclsyntax.TokenTemplateInterp, hclsyntax.TokenTemplateControl:
		return 1
	case hclsyntax.TokenCBrace, hclsyntax.TokenCBrack, hclsyntax.TokenCParen,
		hclsyntax.TokenCQuote, hclsyntax.TokenCHeredoc,
		hclsyntax.TokenTemplateSeqEnd:
		return -1
	case hclsyntax.TokenStar, hclsyntax.TokenSlash, hclsyntax.TokenPlus,
		hclsyntax.TokenMinus, hclsyntax.TokenPercent, hclsyntax.TokenEqual,
		hclsyntax.TokenEqualOp, hclsyntax.TokenNotEqual, hclsyntax.TokenLessThan,
		hclsyntax.TokenLessThanEq, hclsyntax.TokenGreaterThan,
		hclsyntax.TokenGreaterThanEq, hclsyntax.TokenAnd, hclsyntax.TokenOr,
		hclsyntax.TokenBang, hclsyntax.TokenDot, hclsyntax.TokenComma,
		hclsyntax.TokenDoubleColon, hclsyntax.TokenEllipsis, hclsyntax.TokenFatArrow,
		hclsyntax.TokenQuestion, hclsyntax.TokenColon, hclsyntax.TokenQuotedLit,
		hclsyntax.TokenStringLit, hclsyntax.TokenNumberLit, hclsyntax.TokenIdent,
		hclsyntax.TokenComment, hclsyntax.TokenNewline, hclsyntax.TokenEOF,
		hclsyntax.TokenBitwiseAnd, hclsyntax.TokenBitwiseOr, hclsyntax.TokenBitwiseNot,
		hclsyntax.TokenBitwiseXor, hclsyntax.TokenStarStar, hclsyntax.TokenApostrophe,
		hclsyntax.TokenBacktick, hclsyntax.TokenSemicolon, hclsyntax.TokenTabs,
		hclsyntax.TokenInvalid, hclsyntax.TokenBadUTF8, hclsyntax.TokenQuotedNewline,
		hclsyntax.TokenNil:
		return 0
	}
	return 0
}

// matchingClose returns the index of the token closing toks[0], or -1.
func matchingClose(toks hclwrite.Tokens) int {
	depth := 0
	for i, t := range toks {
		depth += nestingDelta(t.Type)
		if depth == 0 {
			return i
		}
	}
	return -1
}

// literalKey returns the sort key for an entry's key tokens: a plain
// name or a quoted string without interpolation.
func literalKey(toks hclwrite.Tokens) (string, bool) {
	switch {
	case len(toks) == 1 && toks[0].Type == hclsyntax.TokenIdent:
		return string(toks[0].Bytes), true
	case len(toks) == 2 && toks[0].Type == hclsyntax.TokenOQuote && toks[1].Type == hclsyntax.TokenCQuote:
		return "", true
	case len(toks) == 3 && toks[0].Type == hclsyntax.TokenOQuote &&
		toks[1].Type == hclsyntax.TokenQuotedLit && toks[2].Type == hclsyntax.TokenCQuote:
		return string(toks[1].Bytes), true
	}
	return "", false
}

// endsLine reports whether t terminates a source line.
func endsLine(t *hclwrite.Token) bool {
	return t.Type == hclsyntax.TokenNewline || (t.Type == hclsyntax.TokenComment && endsInNewline(t))
}

// parseMapEntry reads the entry starting at inner[start]. It fails for
// anything that isn't one `literal key = value` per line, so that the
// caller leaves such a map (a for expression, `(expr) = ...`) alone.
func parseMapEntry(inner hclwrite.Tokens, start int) (mapEntry, bool) {
	e := mapEntry{start: start}
	sep, depth := -1, 0
scan:
	for i := start; i < len(inner); i++ {
		t := inner[i]
		depth += nestingDelta(t.Type)
		if depth != 0 {
			continue
		}
		switch {
		case (t.Type == hclsyntax.TokenEqual || t.Type == hclsyntax.TokenColon) && sep < 0:
			sep = i
		case t.Type == hclsyntax.TokenComma && (i+1 == len(inner) || !endsLine(inner[i+1])):
			return e, false // a second entry on the same line
		case endsLine(t):
			e.end = i + 1
			break scan
		}
	}
	if sep < 0 || e.end == 0 {
		return e, false
	}

	var ok bool
	if e.key, ok = literalKey(inner[start:sep]); !ok {
		return e, false
	}

	e.valStart, e.valEnd = sep+1, sep+1
	if inner[e.valStart].Type == hclsyntax.TokenOBrace {
		closeIdx := e.valStart + matchingClose(inner[e.valStart:e.end])
		nested := true
		for _, t := range inner[closeIdx+1 : e.end] {
			if t.Type != hclsyntax.TokenComma && t.Type != hclsyntax.TokenComment && t.Type != hclsyntax.TokenNewline {
				nested = false // e.g. `{ ... }["x"]`
			}
		}
		if nested {
			e.valEnd = closeIdx + 1
		}
	}
	return e, true
}

// splitMapEntries splits the tokens between a map's braces into entries.
func splitMapEntries(inner hclwrite.Tokens) ([]mapEntry, bool) {
	var entries []mapEntry
	seen := make(map[string]bool)
	for i := 0; i < len(inner); {
		if t := inner[i].Type; t == hclsyntax.TokenNewline || t == hclsyntax.TokenComment {
			i++
			continue
		}
		e, ok := parseMapEntry(inner, i)
		if !ok || seen[e.key] {
			return nil, false
		}
		seen[e.key] = true
		entries = append(entries, e)
		i = e.end
	}
	return entries, len(entries) > 0
}

// sortMapTokens sorts the entries of the multi-line object expression
// toks by key, then those of its entries' own map values, for levels
// levels (negative: all of them). Comments follow the same section rule
// as locals attributes. It reports false, returning toks as is, when
// nothing moves or toks isn't a map that can be reordered safely.
func sortMapTokens(toks hclwrite.Tokens, levels int) (hclwrite.Tokens, bool) {
	last := len(toks) - 1
	if levels == 0 || last < 2 || toks[0].Type != hclsyntax.TokenOBrace || matchingClose(toks) != last {
		return toks, false
	}

	// A comment on the opening brace's line belongs to the brace, not to
	// whichever entry ends up first.
	start := 1
	if toks[1].Type == hclsyntax.TokenComment {
		start = 2
	}
	leading := noSeparator()
	if !endsInNewline(toks[start-1]) {
		if toks[start].Type != hclsyntax.TokenNewline {
			return toks, false // single-line map
		}
		leading = oneNewline()
	}

	inner := toks[start:last]
	entries, ok := splitMapEntries(inner)
	if !ok {
		return toks, false
	}

	// Rebuild inner with every nested map sorted first; items alias it.
	full := make(hclwrite.Tokens, 0, len(inner))
	items := make([]sortItem, len(entries))
	changed := false
	separated := 0 // entries set off from the previous one
	cursor := 0
	for i, e := range entries {
		gap := inner[cursor:e.start]
		if i > 0 && len(gap) > 0 {
			separated++
		}
		full = append(full, gap...)
		itemStart := len(full)
		full = append(full, inner[e.start:e.valStart]...)
		val, valChanged := sortMapTokens(inner[e.valStart:e.valEnd], max(levels-1, -1))
		changed = changed || valChanged
		full = append(full, val...)
		full = append(full, inner[e.valEnd:e.end]...)
		items[i] = sortItem{key: e.key, toks: full[itemStart:len(full):len(full)]}
		cursor = e.end
	}
	full = append(full, inner[cursor:]...)

	// Entries own their line end, so a non-empty gap is a blank line or
	// a comment. Put blank lines between entries if most of the map does.
	between := noSeparator()
	if separated*2 > len(entries)-1 {
		between = oneNewline()
	}
	sorted := rewriteTokensPreservingGaps(full, items, leading, between, noSeparator(), false)
	if sameOrder(full, sorted) {
		if !changed {
			return toks, false
		}
		sorted = full // already in order: keep its spacing untouched
	}

	out := make(hclwrite.Tokens, 0, len(sorted)+start+1)
	out = append(out, toks[:start]...)
	out = append(out, sorted...)
	return append(out, toks[last]), true
}

// sameOrder reports whether a and b hold the same tokens in the same
// order, ignoring newlines.
func sameOrder(a, b hclwrite.Tokens) bool {
	strip := func(toks hclwrite.Tokens) hclwrite.Tokens {
		return slices.DeleteFunc(slices.Clone(toks), func(t *hclwrite.Token) bool {
			return t.Type == hclsyntax.TokenNewline
		})
	}
	return slices.Equal(strip(a), strip(b))
}

// sortBlockAttributes sorts body's attributes by name, then those of its
// nested blocks. A nested block keeps its position: attributes are only
// sorted within the run between two of them, so none moves across one.
func sortBlockAttributes(body *hclwrite.Body) {
	blocks := body.Blocks()
	for _, b := range blocks {
		sortBlockAttributes(b.Body())
	}
	attrs := body.Attributes()
	if len(attrs) <= 1 {
		return
	}

	opening, full, ok := splitOpeningLine(body.BuildTokens(nil))
	if !ok {
		return
	}
	pos := make(map[*hclwrite.Token]int, len(full))
	for i, t := range full {
		pos[t] = i
	}

	out := make(hclwrite.Tokens, 0, len(full))
	cursor := 0
	sortRun := func(end int) {
		run := full[cursor:end]
		first, last := len(run), 0
		var items []sortItem
		for name, attr := range attrs {
			toks := trimOpeningLine(attr.BuildTokens(nil), opening)
			if p := pos[toks[0]]; p >= cursor && p < end {
				items = append(items, sortItem{key: name, toks: toks})
				first = min(first, p-cursor)
				last = max(last, p-cursor+len(toks))
			}
		}
		if len(items) <= 1 {
			out = append(out, run...)
			return
		}
		// The run's own edges are passed as separators so the blank
		// lines around a nested block survive. An attached comment
		// describes its own attribute here, so it moves with it.
		sorted := rewriteTokensPreservingGaps(run, items, run[:first], noSeparator(), run[last:], false)
		if sameOrder(run, sorted) {
			sorted = run // already in order: keep its spacing untouched
		}
		out = append(out, sorted...)
	}
	for _, b := range blocks {
		toks := trimOpeningLine(b.BuildTokens(nil), opening)
		start := pos[toks[0]]
		sortRun(start)
		out = append(out, toks...)
		cursor = start + len(toks)
	}
	sortRun(len(full))

	body.Clear()
	body.AppendUnstructuredTokens(joinOpeningLine(opening, out))
}

// topLevelAttributeRuns returns the tokens of body's own attributes, keyed by
// the index of the block they precede (len(blocks) for the ones at the end).
// Attributes with no block between them are one run, so that the comments and
// blank lines between them stay as they are.
func topLevelAttributeRuns(body *hclwrite.Body) map[int]hclwrite.Tokens {
	full := body.BuildTokens(nil)
	pos := make(map[*hclwrite.Token]int, len(full))
	for i, t := range full {
		pos[t] = i
	}

	var blockStarts []int
	for _, block := range body.Blocks() {
		blockStarts = append(blockStarts, pos[block.BuildTokens(nil)[0]])
	}

	type span struct{ start, end int }
	spans := make(map[int]span)
	for _, attr := range body.Attributes() {
		toks := attr.BuildTokens(nil)
		start := pos[toks[0]]
		next, _ := slices.BinarySearch(blockStarts, start)
		run, found := spans[next]
		if !found {
			run = span{start: start}
		}
		spans[next] = span{start: min(run.start, start), end: max(run.end, start+len(toks))}
	}

	runs := make(map[int]hclwrite.Tokens, len(spans))
	for next, run := range spans {
		runs[next] = full[run.start:run.end:run.end]
	}
	return runs
}

// ProcessAndSortBlocks sorts supported blocks and their configured attributes.
func ProcessAndSortBlocks(
	file *hclwrite.File,
	allowedBlocks map[string]bool,
	opts SortOptions,
) *hclwrite.File {
	for _, block := range file.Body().Blocks() {
		switch block.Type() {
		case "terraform":
			sortRequiredProvidersInBlock(block)
		case "locals":
			sortLocalsBlock(block, opts.LocalsDepth)
		default:
			// Not for the two above: Body.Attributes still lists the
			// attributes of a body that was already rewritten.
			if opts.AttributeBlocks[block.Type()] {
				sortBlockAttributes(block.Body())
			}
		}
	}

	body := file.Body()
	originalBlocks := body.Blocks()

	// Keys encode the existing two-tier order: "\x00"/"\x01" prefix puts
	// every non-sortable block before every sortable one, non-sortable
	// blocks keep original order (zero-padded index), sortable blocks
	// sort by label. Data blocks use slots in the first tier.
	//
	// Lead comments stay attached here, unlike in reorderBodyAttributes:
	// sections preserve source order, which would conflict with this
	// key scheme's global reordering — stripping could let one comment
	// carve a sortable block out of its "always after non-sortable"
	// slot. A `/* */` banner is still caught, since hclwrite never
	// attaches those; only a directly-touching `#`/`//` comment on a
	// sortable block goes unrecognized here.
	//
	// Top-level attributes (e.g. the inputs of a terragrunt.hcl) are not
	// sorted: like non-sortable blocks they keep their original order.
	attrRuns := topLevelAttributeRuns(body)
	items := make([]sortItem, 0, len(originalBlocks)+len(attrRuns))
	otherIdx := 0
	for i := range len(originalBlocks) + 1 {
		if run := attrRuns[i]; len(run) > 0 {
			items = append(items, sortItem{key: fmt.Sprintf("\x00%08d", otherIdx), toks: run})
			otherIdx++
		}
		if i == len(originalBlocks) {
			break
		}
		block := originalBlocks[i]
		blockType, labels := block.Type(), block.Labels()
		if blockType != dataBlockType && allowedBlocks[blockType] && len(labels) > 0 {
			items = append(items, sortItem{
				key:  "\x01" + labels[0],
				toks: block.BuildTokens(nil),
			})
			continue
		}
		item := sortItem{
			key:  fmt.Sprintf("\x00%08d", otherIdx),
			toks: block.BuildTokens(nil),
		}
		if blockType == dataBlockType && allowedBlocks[blockType] && len(labels) == 2 {
			item.dataLabels = labels
		}
		items = append(items, item)
		otherIdx++
	}

	rewriteBodyPreservingGaps(body, items, noSeparator(), oneNewline(), noSeparator(), false)

	return file
}

// FormatHCLBytes formats the HCL file's content into a byte slice.
func FormatHCLBytes(file *hclwrite.File) []byte {
	return hclwrite.Format(file.Bytes())
}
