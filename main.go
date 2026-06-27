package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"
)

type User struct {
	ID         string   `json:"id"`
	SecretCode string   `json:"secretCode"`
	Name       string   `json:"name"`
	Email      string   `json:"email"`
	Complaints []string `json:"complaints"`
}

type Complaint struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Summary   string `json:"summary"`
	Severity  int    `json:"severity"`
	Status    string `json:"status"`
	UserID    string `json:"userId"`
	Submitted string `json:"submittedAt"`
}

type App struct {
	users      map[string]User
	usersByID  map[string]User
	complaints map[string]Complaint
	mu         sync.Mutex
	counter    int64
}

func (a *App) generateID() string {
	a.counter++
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), a.counter)
}

func (a *App) generateSecretCode() string {
	a.counter++
	return fmt.Sprintf("SEC-%d-%d", time.Now().UnixNano(), a.counter)
}
func (a *App) isAdminUnsafe(secretCode string) bool {
	user, exists := a.users[secretCode]
	if !exists {
		return false
	}
	return user.Email == "admin@bugsmirror.com"
}

func (a *App) isAdmin(secretCode string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.isAdminUnsafe(secretCode)
}

// ====================== HANDLERS ======================

func (a *App) registerHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	a.mu.Lock()
	secret := a.generateSecretCode()
	id := a.generateID()

	user := User{
		ID:         id,
		SecretCode: secret,
		Name:       req.Name,
		Email:      req.Email,
		Complaints: []string{},
	}
	a.users[secret] = user
    a.usersByID[user.ID] = user
    a.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(user)
}

func (a *App) loginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		SecretCode string `json:"secretCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	a.mu.Lock()
	user, exists := a.users[req.SecretCode]
	a.mu.Unlock()

	if !exists {
		http.Error(w, "Invalid secret code", http.StatusUnauthorized)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(user)
}

func (a *App) submitComplaintHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	secretCode := r.Header.Get("X-Secret-Code")
	if secretCode == "" {
		http.Error(w, "Secret code required", http.StatusUnauthorized)
		return
	}

	var req struct {
		Title    string `json:"title"`
		Summary  string `json:"summary"`
		Severity int    `json:"severity"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	user, exists := a.users[secretCode]
	if !exists {
		http.Error(w, "User not found", http.StatusUnauthorized)
		return
	}

	compID := a.generateID()
	complaint := Complaint{
		ID:        compID,
		Title:     req.Title,
		Summary:   req.Summary,
		Severity:  req.Severity,
		Status:    "open",
		UserID:    user.ID,
		Submitted: time.Now().Format(time.RFC3339),
	}
	a.complaints[compID] = complaint
    user.Complaints = append(user.Complaints, compID)
    a.users[secretCode] = user
    a.usersByID[user.ID] = user

	

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(complaint)
}

func (a *App) getUserComplaintsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	secretCode := r.Header.Get("X-Secret-Code")
	if secretCode == "" {
		http.Error(w, "Secret code required", http.StatusUnauthorized)
		return
	}

	a.mu.Lock()
	user, exists := a.users[secretCode]
	if !exists {
		a.mu.Unlock()
		http.Error(w, "User not found", http.StatusUnauthorized)
		return
	}

	var userComplaints []Complaint
	for _, cid := range user.Complaints {
		if c, ok := a.complaints[cid]; ok {
			userComplaints = append(userComplaints, c)
		}
	}
	a.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(userComplaints)
}

func (a *App) getAllComplaintsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	secretCode := r.Header.Get("X-Secret-Code")
	if !a.isAdmin(secretCode) {
		http.Error(w, "Admin access only", http.StatusForbidden)
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	type ComplaintWithUser struct {
		Complaint
		UserName string `json:"userName"`
	}

	var all []ComplaintWithUser
	for _, c := range a.complaints {
	u := a.usersByID[c.UserID]
	all = append(all, ComplaintWithUser{c, u.Name})
}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(all)
}

func (a *App) viewComplaintHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	secretCode := r.Header.Get("X-Secret-Code")
	complaintID := r.URL.Query().Get("id")

	fmt.Println("Received ID:", complaintID)
	fmt.Println("Secret Code:", secretCode)

	if complaintID == "" {
		http.Error(w, "Complaint ID required as ?id=xxx", http.StatusBadRequest)
		return
	}

	a.mu.Lock()
	comp, exists := a.complaints[complaintID]
	a.mu.Unlock()

	if !exists {
		http.Error(w, "Complaint not found", http.StatusNotFound)
		return
	}

	a.mu.Lock()
    user, userExists := a.users[secretCode]
    isAdmin := a.isAdminUnsafe(secretCode)
    a.mu.Unlock()

	if !userExists && !isAdmin {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if !isAdmin && comp.UserID != user.ID {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(comp)
}

func (a *App) resolveComplaintHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	secretCode := r.Header.Get("X-Secret-Code")
	if !a.isAdmin(secretCode) {
		http.Error(w, "Admin access only", http.StatusForbidden)
		return
	}

	var req struct {
		ComplaintID string `json:"complaintId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	comp, exists := a.complaints[req.ComplaintID]
	if !exists {
		http.Error(w, "Complaint not found", http.StatusNotFound)
		return
	}

	comp.Status = "resolved"
	a.complaints[req.ComplaintID] = comp

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"message": "Complaint resolved successfully"})
}

// ====================== MAIN ======================
func main() {
	app := &App{
	users:      make(map[string]User),
	usersByID:  make(map[string]User),
	complaints: make(map[string]Complaint),
}

	http.HandleFunc("/register", app.registerHandler)
	http.HandleFunc("/login", app.loginHandler)
	http.HandleFunc("/submitComplaint", app.submitComplaintHandler)
	http.HandleFunc("/getAllComplaintsForUser", app.getUserComplaintsHandler)
	http.HandleFunc("/getAllComplaintsForAdmin", app.getAllComplaintsHandler)
	http.HandleFunc("/viewComplaint", app.viewComplaintHandler)
	http.HandleFunc("/resolveComplaint", app.resolveComplaintHandler)

	fmt.Println("🚀 Complaint Portal Server started at http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}