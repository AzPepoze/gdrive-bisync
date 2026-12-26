package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/utils"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
)

// ============================
// Config
// ============================

const (
	tokenFileMode       os.FileMode = 0600
	stateByteCount                  = 32
	serverShutdownLimit             = 2 * time.Second
	signedInMessage                 = "Signed in. You can close this tab and return to gdrive-bisync."
	accessDeniedMessage             = "Access was not granted. Return to gdrive-bisync to try again."
	pageTemplate                    = "<!DOCTYPE html>\n<html><head><meta charset=\"utf-8\"><title>gdrive-bisync</title></head><body><p>%s</p></body></html>\n"
	authPrompt                      = "consent select_account"
)

var (
	ErrAccessDenied   = errors.New("Google access was not granted")
	ErrNoRefreshToken = errors.New("Google returned no lasting sign-in. Remove this app at https://myaccount.google.com/permissions and sign in again")
)

// ============================
// Types
// ============================

type AuthorizedUser struct {
	Type         string `json:"type"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
}

// SignedIn is a finished sign-in. Nothing is written to disk until Save.
type SignedIn struct {
	Email  string
	client ClientFile
	token  AuthorizedUser
}

// signInOptions holds the parts that tests replace.
type signInOptions struct {
	openBrowser  func(url string) error
	driveOptions []option.ClientOption
	endpoint     oauth2.Endpoint
}

type callbackResult struct {
	code string
	err  error
}

// ============================
// Main logic
// ============================

// Connect opens Drive with the account saved in a token file.
func Connect(ctx context.Context, tokenPath string) (*DriveService, error) {
	client, err := authorize(ctx, tokenPath)
	if err != nil {
		return nil, err
	}
	return NewDriveService(client)
}

func authorize(ctx context.Context, tokenPath string) (*http.Client, error) {
	b, err := os.ReadFile(tokenPath)
	if err != nil {
		return nil, fmt.Errorf("authentication not configured: %w", err)
	}

	if err := os.Chmod(tokenPath, tokenFileMode); err != nil {
		logger.Warn("Failed to make the token file private", "path", tokenPath, "error", err)
	}

	// The token file is created by this application from a locally configured OAuth client.
	creds, err := google.CredentialsFromJSON(ctx, b, drive.DriveScope) //nolint:staticcheck // trusted local authorized-user credentials
	if err != nil {
		return nil, fmt.Errorf("invalid token file: %w", err)
	}

	return oauth2.NewClient(ctx, creds.TokenSource), nil
}

// SignIn opens the browser and waits until the user allowed or refused access, or ctx ends.
// showURL gets the address in case no browser opens.
func SignIn(ctx context.Context, client ClientFile, showURL func(url string)) (*SignedIn, error) {
	return signIn(ctx, client, showURL, signInOptions{
		openBrowser: openBrowser,
		endpoint:    google.Endpoint,
	})
}

// Save keeps the account. Nothing is written before this call.
func (signedIn *SignedIn) Save(clientPath, tokenPath string) error {
	if err := utils.WriteFileAtomic(clientPath, signedIn.client.Content, tokenFileMode); err != nil {
		return err
	}
	return saveToken(tokenPath, signedIn.token)
}

func signIn(ctx context.Context, client ClientFile, showURL func(url string), options signInOptions) (*SignedIn, error) {
	config, err := google.ConfigFromJSON(client.Content, drive.DriveScope)
	if err != nil {
		return nil, fmt.Errorf("read the client file: %w", err)
	}
	config.Endpoint = options.endpoint

	state, err := newState()
	if err != nil {
		return nil, err
	}
	verifier := oauth2.GenerateVerifier()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("start the local sign-in server: %w", err)
	}
	defer func() { _ = listener.Close() }()

	results := make(chan callbackResult, 1)
	server := startCallbackServer(listener, state, results)
	defer shutdownServer(server)

	config.RedirectURL = fmt.Sprintf("http://127.0.0.1:%d", listener.Addr().(*net.TCPAddr).Port)
	authURL := config.AuthCodeURL(state,
		oauth2.AccessTypeOffline,
		oauth2.ApprovalForce,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("prompt", authPrompt),
	)
	showURL(authURL)
	if err := options.openBrowser(authURL); err != nil {
		logger.Warn("Failed to open browser", "error", err)
	}

	code, err := waitForCode(ctx, results)
	if err != nil {
		return nil, err
	}

	tok, err := config.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("exchange the sign-in code: %w", err)
	}
	if tok.RefreshToken == "" {
		return nil, ErrNoRefreshToken
	}

	email, err := fetchEmail(ctx, config, tok, options.driveOptions)
	if err != nil {
		return nil, fmt.Errorf("check the Google account: %w", err)
	}

	token := AuthorizedUser{
		Type:         "authorized_user",
		ClientID:     config.ClientID,
		ClientSecret: config.ClientSecret,
		RefreshToken: tok.RefreshToken,
	}
	return &SignedIn{Email: email, client: client, token: token}, nil
}

func newState() (string, error) {
	buffer := make([]byte, stateByteCount)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(buffer), nil
}

func startCallbackServer(listener net.Listener, state string, results chan<- callbackResult) *http.Server {
	server := &http.Server{Handler: callbackHandler(state, results)}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			deliver(results, callbackResult{err: fmt.Errorf("the local sign-in server stopped: %w", err)})
		}
	}()
	return server
}

// callbackHandler ignores any request whose state differs, so only the sign-in this app started can finish.
func callbackHandler(state string, results chan<- callbackResult) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		if query.Get("state") != state {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		if query.Get("error") != "" {
			writePage(writer, accessDeniedMessage)
			deliver(results, callbackResult{err: ErrAccessDenied})
			return
		}
		if code := query.Get("code"); code != "" {
			writePage(writer, signedInMessage)
			deliver(results, callbackResult{code: code})
			return
		}
		writer.WriteHeader(http.StatusBadRequest)
	})
}

func writePage(writer http.ResponseWriter, message string) {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := fmt.Fprintf(writer, pageTemplate, message); err != nil {
		logger.Warn("Failed to write the sign-in page", "error", err)
	}
}

// deliver never blocks: only the first result is used.
func deliver(results chan<- callbackResult, result callbackResult) {
	select {
	case results <- result:
	default:
	}
}

func waitForCode(ctx context.Context, results <-chan callbackResult) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case result := <-results:
		return result.code, result.err
	}
}

func shutdownServer(server *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), serverShutdownLimit)
	defer cancel()
	_ = server.Shutdown(ctx)
}

func fetchEmail(ctx context.Context, config *oauth2.Config, tok *oauth2.Token, driveOptions []option.ClientOption) (string, error) {
	service, err := newDriveService(config.Client(ctx, tok), driveOptions...)
	if err != nil {
		return "", err
	}
	about, err := service.srv.About.Get().Fields("user(emailAddress)").Context(ctx).Do()
	if err != nil {
		return "", err
	}
	if about.User == nil {
		return "", errors.New("Drive returned no user")
	}
	return about.User.EmailAddress, nil
}

func saveToken(tokenPath string, payload AuthorizedUser) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return utils.WriteFileAtomic(tokenPath, encoded, tokenFileMode)
}

func openBrowser(url string) error {
	var cmd string
	var args []string

	switch runtime.GOOS {
	case "windows":
		cmd = "rundll32"
		args = []string{"url.dll,FileProtocolHandler"}
	case "darwin":
		cmd = "open"
	default: // "linux", "freebsd", "openbsd", "netbsd"
		cmd = "xdg-open"
	}
	args = append(args, url)
	return exec.Command(cmd, args...).Start()
}
