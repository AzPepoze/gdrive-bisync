package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

const (
	testEmail        = "person@example.test"
	testRefreshToken = "refresh-token"
	testAuthCode     = "auth-code"
	wrongState       = "not-the-state"
)

// visit is one request the fake browser makes to the local callback.
type visit struct {
	wrongState bool
	values     url.Values
	status     int
}

type fakeGoogle struct {
	server       *httptest.Server
	refreshToken string
}

func newFakeGoogle(t *testing.T, refreshToken string) *fakeGoogle {
	t.Helper()
	fake := &fakeGoogle{refreshToken: refreshToken}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", fake.serveToken)
	mux.HandleFunc("/drive/about", serveAbout)
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func (fake *fakeGoogle) serveToken(writer http.ResponseWriter, request *http.Request) {
	token := map[string]any{"access_token": "access-token", "token_type": "Bearer", "expires_in": 3600}
	if fake.refreshToken != "" {
		token["refresh_token"] = fake.refreshToken
	}
	writer.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(writer).Encode(token)
}

func serveAbout(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(writer).Encode(map[string]any{"user": map[string]string{"emailAddress": testEmail}})
}

func testClientFile(t *testing.T) ClientFile {
	t.Helper()
	client, err := ParseClientFile([]byte(desktopClientJSON))
	if err != nil {
		t.Fatalf("test client file refused: %v", err)
	}
	return client
}

func testSignInOptions(fake *fakeGoogle, openBrowser func(string) error) signInOptions {
	return signInOptions{
		openBrowser:  openBrowser,
		driveOptions: []option.ClientOption{option.WithEndpoint(fake.server.URL + "/drive/")},
		endpoint:     oauth2.Endpoint{AuthURL: fake.server.URL + "/auth", TokenURL: fake.server.URL + "/token"},
	}
}

// fakeBrowser follows the redirect in the auth URL once per visit, the way a browser would.
func fakeBrowser(t *testing.T, visits ...visit) func(string) error {
	t.Helper()
	return func(authURL string) error {
		parsed, err := url.Parse(authURL)
		if err != nil {
			return err
		}
		redirect := parsed.Query().Get("redirect_uri")
		for _, current := range visits {
			state := parsed.Query().Get("state")
			if current.wrongState {
				state = wrongState
			}
			query := url.Values{"state": {state}}
			for key, value := range current.values {
				query[key] = value
			}
			response, err := http.Get(redirect + "?" + query.Encode())
			if err != nil {
				return err
			}
			_ = response.Body.Close()
			if response.StatusCode != current.status {
				t.Errorf("callback status = %d, want %d", response.StatusCode, current.status)
			}
		}
		return nil
	}
}

func codeValues() url.Values {
	return url.Values{"code": {testAuthCode}}
}

func TestSignInReturnsEmailAndSaveWritesAcceptedToken(t *testing.T) {
	fake := newFakeGoogle(t, testRefreshToken)
	browser := fakeBrowser(t, visit{values: codeValues(), status: http.StatusOK})

	signedIn, err := signIn(context.Background(), testClientFile(t), func(string) {}, testSignInOptions(fake, browser))
	if err != nil {
		t.Fatalf("sign in failed: %v", err)
	}
	if signedIn.Email != testEmail {
		t.Fatalf("email = %q, want %q", signedIn.Email, testEmail)
	}

	folder := t.TempDir()
	clientPath := filepath.Join(folder, "credentials.json")
	tokenPath := filepath.Join(folder, "token.json")
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Fatalf("sign in wrote %d files before Save", len(entries))
	}
	if err := signedIn.Save(clientPath, tokenPath); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if _, err := authorize(context.Background(), tokenPath); err != nil {
		t.Fatalf("saved token refused: %v", err)
	}
}

func TestSignInAuthURLAsksForRefreshTokenAndAccountChoice(t *testing.T) {
	fake := newFakeGoogle(t, testRefreshToken)
	var authURL string
	browser := func(target string) error {
		authURL = target
		return fakeBrowser(t, visit{values: codeValues(), status: http.StatusOK})(target)
	}

	if _, err := signIn(context.Background(), testClientFile(t), func(string) {}, testSignInOptions(fake, browser)); err != nil {
		t.Fatalf("sign in failed: %v", err)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	if query.Get("access_type") != "offline" || query.Get("prompt") != "consent select_account" {
		t.Fatalf("auth query = %v", query)
	}
	if query.Get("code_challenge_method") != "S256" || query.Get("code_challenge") == "" {
		t.Fatalf("PKCE missing from auth query = %v", query)
	}
}

func TestSignIgnoresWrongStateThenAcceptsRightState(t *testing.T) {
	fake := newFakeGoogle(t, testRefreshToken)
	browser := fakeBrowser(t,
		visit{wrongState: true, values: codeValues(), status: http.StatusBadRequest},
		visit{values: codeValues(), status: http.StatusOK},
	)

	signedIn, err := signIn(context.Background(), testClientFile(t), func(string) {}, testSignInOptions(fake, browser))
	if err != nil {
		t.Fatalf("sign in failed: %v", err)
	}
	if signedIn.Email != testEmail {
		t.Fatalf("email = %q, want %q", signedIn.Email, testEmail)
	}
}

func TestSignInReturnsAccessDenied(t *testing.T) {
	fake := newFakeGoogle(t, testRefreshToken)
	browser := fakeBrowser(t, visit{values: url.Values{"error": {"access_denied"}}, status: http.StatusOK})

	_, err := signIn(context.Background(), testClientFile(t), func(string) {}, testSignInOptions(fake, browser))
	if !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("err = %v, want ErrAccessDenied", err)
	}
}

func TestSignInStopsWhenContextEnds(t *testing.T) {
	fake := newFakeGoogle(t, testRefreshToken)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := signIn(ctx, testClientFile(t), func(string) {}, testSignInOptions(fake, fakeBrowser(t)))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestSignInWithoutRefreshTokenFails(t *testing.T) {
	fake := newFakeGoogle(t, "")
	browser := fakeBrowser(t, visit{values: codeValues(), status: http.StatusOK})

	_, err := signIn(context.Background(), testClientFile(t), func(string) {}, testSignInOptions(fake, browser))
	if !errors.Is(err, ErrNoRefreshToken) {
		t.Fatalf("err = %v, want ErrNoRefreshToken", err)
	}
}
