package main

import (
	"math/rand/v2"
	"strings"
)

// vocabulary starts with the most common words.
var vocabulary = func() []string {
	words := strings.Fields("the and a to at with on we for from in day quiet lake rain tea friends three herons roof drink wait while city")
	for i := range 60_000 {
		stem, ending := i/4, i%4 // the forms of one word
		words = append(words, madeUp(stem)+[]string{"", "s", "ed", "ing"}[ending])
	}
	return words
}()

func madeUp(number int) string {
	const consonants, vowels = "bdfghklmnprstv", "aeiou"
	var word strings.Builder
	for {
		word.WriteByte(consonants[number%len(consonants)])
		number /= len(consonants)
		word.WriteByte(vowels[number%len(vowels)])
		number /= len(vowels)
		if number == 0 {
			return word.String()
		}
	}
}

var (
	random    = rand.New(rand.NewPCG(1, 2))
	word      = rand.NewZipf(random, 1.07, 3, uint64(len(vocabulary)-1))
	character = rand.NewZipf(random, 1.07, 10, 2000)
)

func nextWord() string {
	if random.IntN(1000) > 0 {
		return vocabulary[word.Uint64()]
	}
	sentence := make([]rune, 12)
	for i := range sentence {
		sentence[i] = '一' + rune(character.Uint64())
	}
	return string(sentence)
}
