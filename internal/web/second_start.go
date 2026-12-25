package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

var errNoTab = errors.New("the running app did not open a tab")

// AskForTab asks the running copy of the app to open a tab. The token is the one from the running file.
func AskForTab(ctx context.Context, port int, token secret) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d%s", port, tabPath), nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token.Reveal())
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	client := http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true}, // it uses no proxy
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return errNoTab
	}
	return nil
}
