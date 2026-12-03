package main

import (
  "bytes"
  "encoding/json"
  "regexp"
  "sort"
  "strings"
)

// Matches are one rule, or several separated by commas. Listed, not found from RULE in the grammar: what RULE is
// written as alone is not always a rule elsewhere (BASIC_GAME_EFFECT, DRAFT_EFFECT)
var ruleNonterminal = regexp.MustCompile(`^(RULE|RULE\[.*\]|KEYWORD_RULE|KEYWORD_RULE\[.*\]|TRIGGER_EFFECT|ACTIVATED|_ACTIVATED|STATIC_EFFECT|_STATIC_EFFECT\[.*\]|CASTING_MODIFIER|DECK_CONSTRUCTION|PREGAME_EFFECT)$`)

func trimSpaces(text string, span Span) Span {
  for span.Start < span.End && text[span.Start] == ' ' { span.Start++ }
  for span.End > span.Start && text[span.End-1] == ' ' { span.End-- }
  return span
}

func listItems(text string, span Span) []Span {
  items := []Span{}
  depth, quoted, from := 0, false, span.Start
  for i := span.Start; i < span.End; i++ {
    c := text[i]
    switch {
    case quoted && c == '\\':
      i++
    case c == '"':
      quoted = !quoted
    case quoted:
    case c == '(' || c == '[':
      depth++
    case c == ')' || c == ']':
      depth--
    case c == ',' && depth == 0:
      items = append(items, trimSpaces(text, Span{ from, i }))
      from = i + 1
    }
  }
  return append(items, trimSpaces(text, Span{ from, span.End }))
}

// Every rule and mode of the mtgish text, each mapped to whether it is a mode
func ruleSpans(text string, breadcrumb Breadcrumb, offsets []int, spans map[Span]bool) {
  ref := breadcrumb.MatchReference
  add := func(span Span, mode bool) {
    if _, ok := spans[span]; !ok { spans[span] = mode }
  }
  at := func(b Breadcrumb) Span { return Span{ offsets[b.TokenStart], offsets[b.TokenEnd] } }
  if ruleNonterminal.MatchString(ref) {
    for _, item := range(listItems(text, at(breadcrumb))) { add(item, false) }
  }
  if ref == "PAW_MODE" {
    add(trimSpaces(text, at(breadcrumb)), true)
  }
  for _, child := range(breadcrumb.Breadcrumbs) {
    if ref == "TOP_LEVEL_ACTIONS_LIST" && child.MatchReference == "TOP_LEVEL_ACTIONS" {
      add(trimSpaces(text, at(child)), true)
    }
  }
  for _, child := range(breadcrumb.Breadcrumbs) {
    ruleSpans(text, child, offsets, spans)
  }
}

func reminderTokens(breadcrumb Breadcrumb, reminder []bool) {
  if breadcrumb.MatchReference == "Reminder" || strings.HasPrefix(breadcrumb.MatchReference, "Reminder[") {
    for i := breadcrumb.TokenStart; i < breadcrumb.TokenEnd; i++ { reminder[i] = true }
    return
  }
  for _, child := range(breadcrumb.Breadcrumbs) { reminderTokens(child, reminder) }
}

// The English a match read, without its reminder text
func matchWords(tokens []string, reminder []bool, match Breadcrumb) string {
  lines := []string{}
  var line strings.Builder
  for t := match.TokenStart; t < match.TokenEnd; t++ {
    if tokens[t] == "\n" {
      lines = append(lines, strings.TrimSpace(line.String()))
      line.Reset()
      continue
    }
    if !reminder[t] { line.WriteString(tokens[t]) }
  }
  lines = append(lines, strings.TrimSpace(line.String()))
  return strings.TrimSpace(strings.Join(lines, "\n"))
}

// Words of every rule and mode, in the order they start in the mtgish text: the English of the match that wrote it,
// or "" where no match wrote it alone or with its sibling rules
func RulesText(cardInfo CardInfo, written []Written) []string {
  text := cardInfo.MtgishText
  tokens := cardInfo.EnglishTokens
  offsets := make([]int, len(cardInfo.MtgishTokens) + 1)
  for i, token := range(cardInfo.MtgishTokens) { offsets[i+1] = offsets[i] + len(token) }
  spans := map[Span]bool{}
  ruleSpans(text, cardInfo.MtgishBreadcrumbs, offsets, spans)
  reminder := make([]bool, len(tokens))
  reminderTokens(cardInfo.EnglishBreadcrumbs, reminder)

  // the widest match whose output is a rule itself (parents come first)
  alone := map[Span]int{}
  for i, w := range(written) {
    if _, isSpan := spans[w.Span]; !isSpan { continue }
    if _, ok := alone[w.Span]; !ok { alone[w.Span] = i }
  }

  // whether a match's output is a list of whole rules with this one among them (and, apart, none of which a match
  // writes alone)
  writesWith := func(w Written, span Span, apart bool) bool {
    if w.Start > span.Start || span.End > w.End { return false }
    among := false
    for _, item := range(listItems(text, w.Span)) {
      _, isSpan := spans[item]
      _, written := alone[item]
      if !isSpan || apart && written { return false }
      if item == span { among = true }
    }
    return among
  }

  // The match that wrote a rule: the widest whose output is the rule itself; or else the widest whose output is a
  // list of whole rules, this one among them, none of which a match writes alone (one sentence or ability mtgish
  // writes as several rules: "blocks or becomes blocked", "power and toughness are each"); or else the narrowest
  // whose output is a list of whole rules, this one among them (a rule whose output has others in it, as backup's has
  // the abilities it gives, or which is written either side of another, as a kicker and what it does with a line
  // between); -1 if none
  spanMatch := func(span Span) int {
    if i, ok := alone[span]; ok { return i }
    for i, w := range(written) {
      if writesWith(w, span, true) { return i }
    }
    for i := len(written) - 1; i >= 0; i-- {
      if writesWith(written[i], span, false) { return i }
    }
    return -1
  }

  order := make([]Span, 0, len(spans))
  for span := range(spans) { order = append(order, span) }
  sort.Slice(order, func(i, j int) bool {
    if order[i].Start != order[j].Start { return order[i].Start < order[j].Start }
    return order[i].End > order[j].End
  })
  result := []string{}
  for _, span := range(order) {
    words := ""
    if i := spanMatch(span); i >= 0 { words = matchWords(tokens, reminder, written[i].Match) }
    if spans[span] { words = strings.TrimPrefix(words, "* ") }
    result = append(result, words)
  }
  return result
}

func RulesTextLine(name string, text []string) string {
  var line bytes.Buffer
  encoder := json.NewEncoder(&line)
  encoder.SetEscapeHTML(false)
  encoder.Encode(struct { Name string ; Text []string }{ name, text })
  return line.String()
}
