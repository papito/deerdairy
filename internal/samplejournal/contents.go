package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"time"

	entries "github.com/papito/deerdairy/internal/journal"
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
	firstDay = record{securestore.ID{0x00, 15: 0x01}, "2026-12-23", jsontext.Value(`{"kind":"entry","date":"2026-12-23","created":"2026-12-23T20:05:11.25-05:00","text":"A *quiet* day at the lake.\n\nThree herons.","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":["00000000000000000000000000000002"],"edited":"2026-12-23T20:05:11.25-05:00"}`)}
	postcard = newFile(securestore.ID{0x00, 15: 0x02}, "a postcard", "Grüße vom See 🏞.txt", "text/plain; charset=utf-8", false, []byte("Wish you were here.\n"))

	olderCopy = contents{
		ContentVersion: entries.ContentVersion.Number,
		LastChange:     time.Date(2026, 12, 24, 21, 15, 0, 0, time.FixedZone("", -5*60*60)),
		Records: []record{
			firstDay,
			{securestore.ID{0x7f, 1}, "2026-12-24", jsontext.Value(`{"kind":"entry","date":"2026-12-24","created":"2026-12-24T21:10:00-05:00","text":"To be continued","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"edited":"2026-12-24T21:12:00-05:00"}`)},
			{securestore.ID{0xc0, 1}, "2026-12-24", jsontext.Value(`{"kind":"entry","date":"2026-12-24","created":"2026-12-24T21:15:00-05:00","text":"Deleted for good later","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"edited":"2026-12-24T21:15:00-05:00"}`)},
		},
		Files: []file{
			postcard,
			newFile(securestore.ID{0x80, 1}, "a list", "shopping.txt", "text/plain", false, []byte("Film, batteries, tea\n")),
		},
	}

	journal = contents{
		ContentVersion: entries.ContentVersion.Number,
		LastChange:     time.Date(2026, 12, 25, 8, 30, 0, 500_000_000, time.FixedZone("", 60*60)),
		Records: []record{
			firstDay,
			{securestore.ID{0x20, 1}, "", jsontext.Value(`{"":"","numbers":[0,-2.5,9007199254740991],"others":[true,null,{},[]]}`)},
			{securestore.ID{0x20, 2}, "2026-12-26", jsontext.Value(`{"kind":"entry","date":"2026-12-26","created":"2026-12-25T00:30:00+01:00","text":"An accent of its own: e\u0301. A family: 👩‍👩‍👧. Music: 𝄞. Right to left: יום שקט.\r\n\tQuotes: \"' Backslash: \\ HTML: </script>&amp; Invisible: \u0000\u001f\u2028\ufeff","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"edited":"2026-12-25T00:31:00+01:00"}`)},
			{securestore.ID{0x20, 4}, "Fähre → 日記 🦌", jsontext.Value(`{"text":"A record that the app ignores"}`)},
			{securestore.ID{0x30, 1}, "past version", jsontext.Value(`{"kind":"past version","entry":"7f010000000000000000000000000000","kept":"2026-12-25T07:20:00Z","text":"To be continued","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"edited":"2026-12-24T21:12:00-05:00"}`)},
			{securestore.ID{0x30, 2}, "past version", jsontext.Value(`{"kind":"past version","entry":"7f010000000000000000000000000000","kept":"2026-12-25T07:25:00Z","text":"To be continued tomorrow","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":["a0020000000000000000000000000000"],"attachments":[],"edited":"2026-12-25T08:25:00+01:00","writerNotTold":true}`)},
			{securestore.ID{0x7f, 1}, "2026-12-24", jsontext.Value(`{"kind":"entry","date":"2026-12-24","created":"2026-12-24T21:10:00-05:00","text":"Continued, and finished.","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":["a0010000000000000000000000000000","a0020000000000000000000000000000"],"attachments":[],"edited":"2026-12-25T08:20:00+01:00"}`)},
			{securestore.ID{0x7f, 2}, "2026-12-25", jsontext.Value(`{"kind":"entry","date":"2026-12-25","created":"2026-12-25T08:28:00+01:00","text":"In Recently deleted","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"edited":"2026-12-25T08:29:00+01:00","deleted":"2026-12-25T07:30:00Z"}`)},
			{securestore.ID{0x7f, 3}, "2026-12-24", jsontext.Value(`{"kind":"entry","date":"2026-12-24","created":"2026-12-25T08:26:00+01:00","text":"","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":["a0020000000000000000000000000000"],"attachments":[],"edited":"2026-12-25T08:26:00+01:00","deleted":"2026-12-25T07:29:30Z","deletedWithTag":true}`)},
			{securestore.ID{0x7f, 4}, "2026-12-25", jsontext.Value(`{"kind":"entry","date":"2026-12-25","created":"2026-12-25T08:27:00+01:00","text":"Kept from another tab","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"edited":"2026-12-25T08:27:00+01:00","writerNotTold":true}`)},
			{securestore.ID{0x90, 3}, "settings", jsontext.Value(`{"kind":"settings","lockAfterMinutes":30,"interfaceFont":"automatic","writingFont":"serif","interfaceTextSize":"normal","writingTextSize":"large","firstDayOfWeek":"sunday","spellChecker":false,"shortcuts":true}`)},
			{securestore.ID{0x90, 4}, "last backup", jsontext.Value(`{"kind":"last backup","made":"2026-12-25T07:28:00Z"}`)},
			{securestore.ID{0xa0, 1}, "tag", jsontext.Value(`{"kind":"tag","name":"Größe & 日記","color":"teal","emoji":"👩‍👩‍👧"}`)},
			{securestore.ID{0xa0, 2}, "tag", jsontext.Value(`{"kind":"tag","name":"Commute","deleted":"2026-12-25T07:29:30Z"}`)},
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
