package comfyui

import (
	"regexp"
	"strings"
)

// DualCLIPPrompt mirrors the return value of splitPromptForDualCLIP
// (apps/server/src/services/comfyui/utils/promptSplitter.ts:12-19).
type DualCLIPPrompt struct {
	ClipLPrompt string
	T5XXLPrompt string
}

// promptSeparator matches JavaScript's /\s/ whitespace set plus commas, so
// String.prototype.split(/[\s,]+/) semantics hold for non-ASCII spaces too.
var promptSeparator = regexp.MustCompile("[\t\n\v\f\r \u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000\ufeff,]+")

// splitPromptWords emulates JavaScript String.prototype.split(/[\s,]+/) for
// the prompt strings handled by the baseline splitter, including the
// empty-string special case ([""]).
func splitPromptWords(value string) []string {
	if value == "" {
		return []string{""}
	}
	return promptSeparator.Split(value, -1)
}

// SplitPromptForDualCLIP mirrors splitPromptForDualCLIP
// (utils/promptSplitter.ts:22-131). T5-XXL receives the untouched prompt;
// CLIP-L receives the detected style phrases (or the full prompt when no
// style keyword or adjective is found).
func SplitPromptForDualCLIP(prompt string) DualCLIPPrompt {
	if prompt == "" {
		return DualCLIPPrompt{ClipLPrompt: "", T5XXLPrompt: ""}
	}

	styleKeywords := GetAllStyleKeywords()
	compoundStyles := GetCompoundStyles()

	lowerPrompt := strings.ToLower(prompt)
	words := splitPromptWords(prompt)
	lowerWords := splitPromptWords(lowerPrompt)
	if len(lowerWords) != len(words) {
		lowerWords = make([]string, len(words))
		for i, word := range words {
			lowerWords[i] = strings.ToLower(word)
		}
	}

	stylePhrases := make([]string, 0)
	processedIndices := make(map[int]struct{})

	// 1. Compound styles have the highest priority.
	for _, compound := range compoundStyles {
		compoundLower := strings.ToLower(compound)
		index := strings.Index(lowerPrompt, compoundLower)
		if index == -1 {
			continue
		}
		prefixEnd := index
		if prefixEnd > len(prompt) {
			prefixEnd = len(prompt)
		}
		beforeWords := 0
		for _, word := range splitPromptWords(prompt[:prefixEnd]) {
			if word != "" {
				beforeWords++
			}
		}

		compoundWordCount := len(strings.Fields(compound))
		phraseWords := make([]string, 0, compoundWordCount)
		for i := beforeWords; i < beforeWords+compoundWordCount; i++ {
			if i >= 0 && i < len(words) && words[i] != "" {
				phraseWords = append(phraseWords, words[i])
				processedIndices[i] = struct{}{}
			}
		}
		if len(phraseWords) > 0 {
			stylePhrases = append(stylePhrases, strings.Join(phraseWords, " "))
		}
	}

	// 2. Individual style keywords and synonyms, then style adjectives.
	for i := 0; i < len(words); i++ {
		if _, processed := processedIndices[i]; processed {
			continue
		}

		word := words[i]
		lowerWord := lowerWords[i]
		isStyleWord := false

		normalizedWord := NormalizeStyleTerm(lowerWord)

		for _, keyword := range styleKeywords {
			keywordWords := strings.Fields(strings.ToLower(keyword))

			if len(keywordWords) == 1 {
				if lowerWord == keywordWords[0] || normalizedWord == keywordWords[0] {
					stylePhrases = append(stylePhrases, word)
					processedIndices[i] = struct{}{}
					isStyleWord = true
					break
				}
			} else if len(keywordWords) > 1 && i+len(keywordWords) <= len(words) {
				sequence := strings.Join(lowerWords[i:i+len(keywordWords)], " ")
				if sequence == strings.ToLower(keyword) {
					phraseWords := make([]string, 0, len(keywordWords))
					for j := 0; j < len(keywordWords); j++ {
						phraseWords = append(phraseWords, words[i+j])
						processedIndices[i+j] = struct{}{}
					}
					stylePhrases = append(stylePhrases, strings.Join(phraseWords, " "))
					i += len(keywordWords) - 1
					isStyleWord = true
					break
				}
			}
		}

		if !isStyleWord {
			if _, processed := processedIndices[i]; !processed {
				adjectives := ExtractStyleAdjectives([]string{word})
				if len(adjectives) > 0 {
					stylePhrases = append(stylePhrases, word)
					processedIndices[i] = struct{}{}
				}
			}
		}
	}

	if len(stylePhrases) > 0 {
		seen := make(map[string]struct{}, len(stylePhrases))
		uniquePhrases := make([]string, 0, len(stylePhrases))
		for _, phrase := range stylePhrases {
			if _, exists := seen[phrase]; exists {
				continue
			}
			seen[phrase] = struct{}{}
			uniquePhrases = append(uniquePhrases, phrase)
		}
		return DualCLIPPrompt{
			ClipLPrompt: strings.Join(uniquePhrases, " "),
			T5XXLPrompt: prompt,
		}
	}

	return DualCLIPPrompt{
		ClipLPrompt: prompt,
		T5XXLPrompt: prompt,
	}
}
