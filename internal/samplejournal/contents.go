package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

// These secrets are made up, so they can be public.
var secrets = struct {
	Passphrase      string `json:"passphrase"`
	RecoveryKey     string `json:"recoveryKey"`
	OlderPassphrase string `json:"olderPassphrase"`
}{
	Passphrase:      "crème brûlée at ½ past 7",
	RecoveryKey:     "VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N",
	OlderPassphrase: "three herons by the lake",
}

var (
	passphrase      = must(securestore.NewPassphrase(secrets.Passphrase))
	recoveryKey     = must(securestore.ParseRecoveryKey(secrets.RecoveryKey))
	olderPassphrase = must(securestore.NewPassphrase(secrets.OlderPassphrase))
)

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

// contents is what a program that reads the journal should find. The lists are sorted by identifier.
type contents struct {
	ContentVersion int       `json:"contentVersion"`
	LastChange     time.Time `json:"lastChange"`
	Records        []record  `json:"records"`
	Files          []file    `json:"files"`
}

type record struct {
	ID          securestore.ID `json:"id"`
	Description string         `json:"description"`
	Content     jsontext.Value `json:"content"`
}

type file struct {
	ID          securestore.ID `json:"id"`
	Description string         `json:"description"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Size        int64          `json:"size"`
	Checksum    string         `json:"sha256"`
	Replaceable bool           `json:"replaceable"`
	content     []byte
}

func newFile(id securestore.ID, description, name, mediaType string, replaceable bool, content []byte) file {
	sum := sha256.Sum256(content)
	return file{id, description, name, mediaType, int64(len(content)), hex.EncodeToString(sum[:]), replaceable, content}
}

var (
	firstDay = record{securestore.ID{0x00, 15: 0x01}, "2026-12-23", jsontext.Value(`{"text":"A quiet day at the lake.\n\nThree herons."}`)}
	postcard = newFile(securestore.ID{0x00, 15: 0x02}, "a postcard", "Grüße vom See 🏞.txt", "text/plain; charset=utf-8", false, []byte("Wish you were here.\n"))

	olderCopy = contents{
		ContentVersion: 1,
		LastChange:     time.Date(2026, 12, 24, 21, 15, 0, 0, time.FixedZone("", -5*60*60)),
		Records: []record{
			firstDay,
			{securestore.ID{0x7f, 1}, "2026-12-24", jsontext.Value(`{"text":"To be continued"}`)},
			{securestore.ID{0xc0, 1}, "2026-12-24", jsontext.Value(`{"text":"Deleted later"}`)},
		},
		Files: []file{
			postcard,
			newFile(securestore.ID{0x80, 1}, "a list", "shopping.txt", "text/plain", false, []byte("Film, batteries, tea\n")),
		},
	}

	journal = contents{
		ContentVersion: 1,
		LastChange:     time.Date(2026, 12, 25, 8, 30, 0, 500_000_000, time.FixedZone("", 60*60)),
		Records: []record{
			firstDay,
			{securestore.ID{0x20, 1}, "", jsontext.Value(`{"":"","numbers":[0,-2.5,9007199254740991],"others":[true,null,{},[]]}`)},
			{securestore.ID{0x20, 2}, "Fähre → 日記 🦌", jsontext.Value(`{"text":"An accent of its own: e\u0301. A family: 👩‍👩‍👧. Music: 𝄞. Right to left: יום שקט.\r\n\tQuotes: \"' Backslash: \\ HTML: </script>&amp; Invisible: \u0000\u001f\u2028\ufeff"}`)},
			{securestore.ID{0x7f, 1}, "2026-12-24", jsontext.Value(`{"text":"Continued, and finished."}`)},
			{securestore.ID(bytes.Repeat([]byte{0xff}, 16)), "2026-12-25", jsontext.Value(`"Only a text"`)},
		},
		Files: []file{
			postcard,
			newFile(securestore.ID{0x20, 3}, "", "", "", false, nil),
			newFile(securestore.ID{0x90, 1}, "a recording", "rain.wav", "audio/wav", false, bytes.Repeat([]byte("Rain on the roof. "), 60_000)),
			newFile(securestore.ID{0x90, 2}, "a small picture", "rain.webp", "image/webp", true, []byte("Not really a picture")),
		},
	}
)
