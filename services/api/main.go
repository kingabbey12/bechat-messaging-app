package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type apiResponse struct {
	OK      bool        `json:"ok"`
	Message string      `json:"message,omitempty"`
	Data    interface{} `json:"data,omitempty"`
}

type user struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	About       string `json:"about"`
	AvatarURL   string `json:"avatarUrl"`
}

type inMemoryStore struct {
	mu    sync.RWMutex
	users map[string]user
}

var store = &inMemoryStore{users: map[string]user{}}

type ctxKeyUserID struct{}

func main() {
	port := getEnv("API_PORT", "8080")
	secret := getEnv("API_JWT_SECRET", "dev-secret-change-me")
	mux := http.NewServeMux()

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, apiResponse{OK: true, Message: "ok"})
	})

	mux.HandleFunc("/v1/auth/otp/request", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, apiResponse{OK: false, Message: "method not allowed"})
			return
		}
		writeJSON(w, http.StatusOK, apiResponse{OK: true, Message: "otp sent"})
	})

	mux.HandleFunc("/v1/auth/otp/verify", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, apiResponse{OK: false, Message: "method not allowed"})
			return
		}
		uid := randomID()
		store.mu.Lock()
		if _, exists := store.users[uid]; !exists {
			store.users[uid] = user{ID: uid, DisplayName: "New User", About: "", AvatarURL: ""}
		}
		store.mu.Unlock()
		token := signToken(uid, secret)
		writeJSON(w, http.StatusOK, apiResponse{OK: true, Data: map[string]string{"token": token, "userId": uid}})
	})

	// Media upload (dev-only): POST multipart form with key "file"; returns { path: "/media/<name>" }
	mux.HandleFunc("/v1/media/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, apiResponse{OK: false, Message: "method not allowed"})
			return
		}
		// Optional: auth in future
		// Limit size to ~20MB
		r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
		if err := r.ParseMultipartForm(25 << 20); err != nil {
			writeJSON(w, 400, apiResponse{OK: false, Message: "invalid form"})
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, 400, apiResponse{OK: false, Message: "file required"})
			return
		}
		defer file.Close()
		_ = os.MkdirAll("./media", 0o755)
		ext := filepath.Ext(header.Filename)
		name := fmt.Sprintf("%d_%s", time.Now().UnixNano(), randomID()) + ext
		path := filepath.Join("./media", name)
		out, err := os.Create(path)
		if err != nil {
			writeJSON(w, 500, apiResponse{OK: false, Message: "save failed"})
			return
		}
		defer out.Close()
		if _, err := io.Copy(out, file); err != nil {
			writeJSON(w, 500, apiResponse{OK: false, Message: "save failed"})
			return
		}
		writeJSON(w, 200, apiResponse{OK: true, Data: map[string]string{"path": "/media/" + name}})
	})

	// Serve uploaded media files
	mux.Handle("/media/", http.StripPrefix("/media/", http.FileServer(http.Dir("./media"))))

	mux.Handle("/v1/profile", authMiddleware(secret, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			uid := r.Context().Value(ctxKeyUserID{}).(string)
			store.mu.RLock()
			u := store.users[uid]
			store.mu.RUnlock()
			writeJSON(w, http.StatusOK, apiResponse{OK: true, Data: u})
		case http.MethodPut:
			uid := r.Context().Value(ctxKeyUserID{}).(string)
			body, _ := io.ReadAll(r.Body)
			var p user
			_ = json.Unmarshal(body, &p)
			p.ID = uid
			store.mu.Lock()
			store.users[uid] = p
			store.mu.Unlock()
			writeJSON(w, http.StatusOK, apiResponse{OK: true, Data: p})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, apiResponse{OK: false, Message: "method not allowed"})
		}
	})))

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      corsMiddleware(loggingMiddleware(mux)),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	log.Printf("api listening on :%s", port)
	log.Fatal(srv.ListenAndServe())
}

func authMiddleware(secret string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ah := r.Header.Get("Authorization")
		if !strings.HasPrefix(ah, "Bearer ") {
			writeJSON(w, http.StatusUnauthorized, apiResponse{OK: false, Message: "missing bearer token"})
			return
		}
		tok := strings.TrimPrefix(ah, "Bearer ")
		uid, err := verifyToken(tok, secret)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, apiResponse{OK: false, Message: "invalid token"})
			return
		}
		r = r.WithContext(withUserID(r.Context(), uid))
		next.ServeHTTP(w, r)
	})
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func randomID() string {
	rand.Seed(time.Now().UnixNano())
	alphabet := "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 16)
	for i := range b {
		b[i] = alphabet[rand.Intn(len(alphabet))]
	}
	return string(b)
}

func signToken(userID, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(userID))
	sig := mac.Sum(nil)
	return base64.RawURLEncoding.EncodeToString([]byte(userID + "." + base64.RawURLEncoding.EncodeToString(sig)))
}

func verifyToken(token, secret string) (string, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", err
	}
	parts := strings.Split(string(decoded), ".")
	if len(parts) != 2 {
		return "", errors.New("bad token")
	}
	userID := parts[0]
	sigB64 := parts[1]
	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(userID))
	expected := mac.Sum(nil)
	if !hmac.Equal(sig, expected) {
		return "", errors.New("bad sig")
	}
	return userID, nil
}

func withUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, ctxKeyUserID{}, userID)
}
