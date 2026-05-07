package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// Config holds application configuration loaded from config.json
type Config struct {
	AdminPassword    string `json:"admin_password"`
	TelegramBotToken string `json:"telegram_bot_token"`
	TelegramChatID   string `json:"telegram_chat_id"`
	SessionSecret    string `json:"session_secret"`
}

// Global config variable
var config Config

// Session storage (in-memory, will be lost on restart)
var sessions = struct {
	sync.RWMutex
	tokens map[string]time.Time
}{tokens: make(map[string]time.Time)}

// Rate limiter storage - tracks request counts per IP
type rateLimitEntry struct {
	count     int
	resetTime time.Time
}

var rateLimiter = struct {
	sync.RWMutex
	clients map[string]*rateLimitEntry
}{clients: make(map[string]*rateLimitEntry)}

const (
	// Maximum booking requests per IP per hour
	rateLimitMax    = 10
	rateLimitWindow = time.Hour
)

/**
 * @brief Checks if an IP is rate limited
 * @param ip Client IP address
 * @return true if request should be blocked, false if allowed
 */
func isRateLimited(ip string) bool {
	rateLimiter.Lock()
	defer rateLimiter.Unlock()

	now := time.Now()
	entry, exists := rateLimiter.clients[ip]

	if !exists || now.After(entry.resetTime) {
		// New entry or expired - reset counter
		rateLimiter.clients[ip] = &rateLimitEntry{
			count:     1,
			resetTime: now.Add(rateLimitWindow),
		}
		return false
	}

	// Check if over limit
	if entry.count >= rateLimitMax {
		log.Printf("⚠️ [RATE LIMIT] IP %s превысил лимит (%d запросов)\n", ip, entry.count)
		return true
	}

	// Increment counter
	entry.count++
	return false
}

/**
 * @brief Extracts real client IP from request (handles proxies)
 * @param r HTTP request
 * @return Client IP address
 */
func getClientIP(r *http.Request) string {
	// Check X-Forwarded-For header (set by proxies like Caddy/Nginx)
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// Take first IP in the list
		if idx := strings.Index(xff, ","); idx != -1 {
			return strings.TrimSpace(xff[:idx])
		}
		return strings.TrimSpace(xff)
	}

	// Check X-Real-IP header
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}

	// Fall back to RemoteAddr
	ip := r.RemoteAddr
	if idx := strings.LastIndex(ip, ":"); idx != -1 {
		return ip[:idx]
	}
	return ip
}

/**
 * @brief Loads configuration from config.json file
 * @return Config structure with loaded values
 */
func loadConfig() Config {
	file, err := os.Open("config.json")
	if err != nil {
		log.Fatal("❌ Не удалось открыть config.json: ", err)
	}
	defer file.Close()

	var cfg Config
	if err := json.NewDecoder(file).Decode(&cfg); err != nil {
		log.Fatal("❌ Ошибка парсинга config.json: ", err)
	}

	// Validate required fields
	if cfg.AdminPassword == "" {
		log.Fatal("❌ Пароль админа не может быть пустым! Установите admin_password в config.json")
	}

	log.Println("✅ Конфигурация загружена из config.json")
	return cfg
}

/**
 * @brief Generates a random session token
 * @return 32-character hex string
 */
func generateSessionToken() string {
	bytes := make([]byte, 16)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

/**
 * @brief Creates a new session and returns the token
 * @return Session token string
 */
func createSession() string {
	token := generateSessionToken()
	sessions.Lock()
	sessions.tokens[token] = time.Now().Add(24 * time.Hour) // Session expires in 24 hours
	sessions.Unlock()
	return token
}

/**
 * @brief Validates a session token
 * @param token Session token to validate
 * @return true if session is valid, false otherwise
 */
func validateSession(token string) bool {
	sessions.RLock()
	expiry, exists := sessions.tokens[token]
	sessions.RUnlock()

	if !exists {
		return false
	}

	if time.Now().After(expiry) {
		// Session expired, remove it
		sessions.Lock()
		delete(sessions.tokens, token)
		sessions.Unlock()
		return false
	}

	return true
}

/**
 * @brief Middleware to check admin authentication
 * @param next Handler to call if authenticated
 * @return http.HandlerFunc that checks auth before calling next
 */
func authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("admin_session")
		if err != nil || !validateSession(cookie.Value) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

/**
 * @brief API auth middleware - returns 401 instead of redirect
 */
func apiAuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("admin_session")
		if err != nil || !validateSession(cookie.Value) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// Структура бронирования
type Booking struct {
	ID        int
	GuestName string
	StartDate time.Time
	EndDate   time.Time
}

func initDB() *sql.DB {
	db, err := sql.Open("sqlite3", "./booking.db")
	if err != nil {
		log.Fatal(err)
	}

	// Создаем таблицу бронирований, если её нет
	query := `
	CREATE TABLE IF NOT EXISTS bookings (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		guest_name TEXT,
		contact TEXT,
		start_date DATE,
		end_date DATE,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);`
	_, err = db.Exec(query)
	if err != nil {
		log.Fatal("Ошибка создания таблицы bookings:", err)
	}

	// Добавляем колонки если их нет (для существующих БД)
	db.Exec("ALTER TABLE bookings ADD COLUMN contact TEXT")
	db.Exec("ALTER TABLE bookings ADD COLUMN created_at DATETIME DEFAULT CURRENT_TIMESTAMP")
	db.Exec("ALTER TABLE bookings ADD COLUMN total_price INTEGER DEFAULT 0")

	// Создаем таблицу цен по датам
	queryPrices := `
	CREATE TABLE IF NOT EXISTS prices (
		date DATE PRIMARY KEY,
		price INTEGER DEFAULT 3000
	);`
	_, err = db.Exec(queryPrices)
	if err != nil {
		log.Fatal("Ошибка создания таблицы prices:", err)
	}

	// Создаем таблицу настроек
	querySettings := `
	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT
	);`
	_, err = db.Exec(querySettings)
	if err != nil {
		log.Fatal("Ошибка создания таблицы settings:", err)
	}

	// Устанавливаем значения по умолчанию для базовых цен, если их нет
	db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES ('default_price', '3000')`)
	db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES ('default_price_weekend', '4000')`)

	// Создаем таблицу посещений
	queryVisits := `
	CREATE TABLE IF NOT EXISTS visits (
		date DATE PRIMARY KEY,
		count INTEGER DEFAULT 0
	);`
	_, err = db.Exec(queryVisits)
	if err != nil {
		log.Fatal("Ошибка создания таблицы visits:", err)
	}

	log.Println("✅ База данных инициализирована (таблицы: bookings, prices, settings, visits)")
	return db
}

/**
 * @brief Records a page visit in the database
 * @param db Database connection
 *
 * Increments the visit counter for the current date.
 * If no record exists for today, creates a new one with count=1.
 */
func recordVisit(db *sql.DB) {
	today := time.Now().Format("2006-01-02")
	_, err := db.Exec(`
		INSERT INTO visits (date, count) VALUES (?, 1)
		ON CONFLICT(date) DO UPDATE SET count = count + 1
	`, today)
	if err != nil {
		log.Printf("⚠️ Ошибка записи посещения: %v", err)
	}
}

// Проверка: свободен ли домик на эти даты?
func isAvailable(db *sql.DB, start, end string) bool {
    log.Println("test isAvailable.")
	var count int
	// Логика: бронь пересекается, если (Новый_Старт < Существующий_Конец) 
	// И (Новый_Конец > Существующий_Старт)
	query := `SELECT COUNT(*) FROM bookings 
              WHERE (start_date < ?) AND (end_date > ?)`
	
	err := db.QueryRow(query, end, start).Scan(&count)
	if err != nil {
        log.Println("the house is occupied.")
		return false
	}
    log.Println("the house is free.")
	return count == 0
}


// Валидация телефона (российский формат)
func isValidPhone(phone string) bool {
	// Убираем все кроме цифр
	re := regexp.MustCompile(`[^\d]`)
	digits := re.ReplaceAllString(phone, "")
	
	// Российский номер: 10-11 цифр
	return len(digits) >= 10 && len(digits) <= 11
}

// Валидация Telegram username
func isValidTelegram(tg string) bool {
	// @username или просто username, минимум 5 символов
	tg = strings.TrimPrefix(tg, "@")
	if len(tg) < 5 {
		return false
	}
	// Только буквы, цифры и подчёркивания
	re := regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{4,}$`)
	return re.MatchString(tg)
}

// Валидация контакта (телефон или телеграм)
func validateContact(contact string) (string, bool) {
	contact = strings.TrimSpace(contact)
	if contact == "" {
		return "", false
	}
	
	// Если начинается с @ или содержит только буквы - это телеграм
	if strings.HasPrefix(contact, "@") || !strings.ContainsAny(contact, "0123456789+()-") {
		if isValidTelegram(contact) {
			// Нормализуем: добавляем @ если нет
			if !strings.HasPrefix(contact, "@") {
				contact = "@" + contact
			}
			return contact, true
		}
		return "", false
	}
	
	// Иначе это телефон
	if isValidPhone(contact) {
		return contact, true
	}
	
	return "", false
}

// Расчёт общей стоимости бронирования
func calculateTotalPrice(db *sql.DB, startDate, endDate time.Time) int {
	total := 0
	
	for d := startDate; d.Before(endDate); d = d.AddDate(0, 0, 1) {
		total += getPriceForDate(db, d)
	}
	
	return total
}

// --- Обработчик формы бронирования ---
func handleBooking(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	clientIP := getClientIP(r)
	log.Printf("📝 [BOOKING] Получен запрос на бронирование от IP: %s\n", clientIP)

	// Check rate limit
	if isRateLimited(clientIP) {
		log.Printf("🚫 [BOOKING] Запрос заблокирован (rate limit) для IP: %s\n", clientIP)
		fmt.Fprintf(w, `<div class="text-red-500">⏳ Слишком много запросов. Попробуйте позже (через час).</div>`)
		return
	}

	guestName := strings.TrimSpace(r.FormValue("guest_name"))
	contact := strings.TrimSpace(r.FormValue("contact"))
	startDateStr := r.FormValue("start_date")
	endDateStr := r.FormValue("end_date")

	// Валидация имени
	if guestName == "" {
		log.Println("❌ [BOOKING] Пустое имя")
		fmt.Fprintf(w, `<div class="text-red-500">❌ Пожалуйста, введите ваше имя</div>`)
		return
	}
	if len(guestName) < 2 {
		log.Println("❌ [BOOKING] Слишком короткое имя")
		fmt.Fprintf(w, `<div class="text-red-500">❌ Имя должно содержать минимум 2 символа</div>`)
		return
	}

	// Валидация контакта
	validContact, isValid := validateContact(contact)
	if !isValid {
		log.Printf("❌ [BOOKING] Неверный контакт: %s\n", contact)
		fmt.Fprintf(w, `<div class="text-red-500">❌ Введите корректный телефон (+7...) или Telegram (@username)</div>`)
		return
	}

	// Валидация дат
	if startDateStr == "" || endDateStr == "" {
		log.Println("❌ [BOOKING] Не выбраны даты")
		fmt.Fprintf(w, `<div class="text-red-500">❌ Пожалуйста, выберите даты заезда и выезда</div>`)
		return
	}

	// Проверяем формат дат
	startDate, err1 := time.Parse("2006-01-02", startDateStr)
	endDate, err2 := time.Parse("2006-01-02", endDateStr)
	if err1 != nil || err2 != nil {
		log.Printf("❌ [BOOKING] Неверный формат дат: %s - %s\n", startDateStr, endDateStr)
		fmt.Fprintf(w, `<div class="text-red-500">❌ Неверный формат дат</div>`)
		return
	}

	// Проверяем что дата начала раньше даты окончания
	if !startDate.Before(endDate) {
		log.Println("❌ [BOOKING] Дата начала >= дата окончания")
		fmt.Fprintf(w, `<div class="text-red-500">❌ Дата выезда должна быть позже даты заезда</div>`)
		return
	}

	// Проверяем что дата начала не в прошлом
	today := time.Now().Truncate(24 * time.Hour)
	if startDate.Before(today) {
		log.Println("❌ [BOOKING] Дата в прошлом")
		fmt.Fprintf(w, `<div class="text-red-500">❌ Нельзя забронировать на прошедшую дату</div>`)
		return
	}

	// Проверяем доступность
	if isAvailable(db, startDateStr, endDateStr) {
		// Рассчитываем общую стоимость
		totalPrice := calculateTotalPrice(db, startDate, endDate)
		
		result, err := db.Exec(
			"INSERT INTO bookings (guest_name, contact, start_date, end_date, total_price) VALUES (?, ?, ?, ?, ?)",
			guestName, validContact, startDateStr, endDateStr, totalPrice)
		
		if err != nil {
			log.Printf("❌ [BOOKING] Ошибка при вставке в БД: %v\n", err)
			fmt.Fprintf(w, `<div class="text-red-500">❌ Произошла ошибка сервера</div>`)
			return
		}
		
		insertedID, _ := result.LastInsertId()
		log.Printf("✅ [BOOKING] Новое бронирование #%d: %s, контакт: %s (%s - %s), сумма: %d₽\n", 
			insertedID, guestName, validContact, startDateStr, endDateStr, totalPrice)
		
		// Отправляем уведомление в Telegram (асинхронно)
		go sendTelegramNotification(fmt.Sprintf(
			"🏡 <b>Новое бронирование #%d</b>\n\n👤 Гость: %s\n📞 Контакт: %s\n📅 Даты: %s — %s\n💰 Сумма: %d₽",
			insertedID, guestName, validContact, startDateStr, endDateStr, totalPrice))

		fmt.Fprintf(w, `<div class="text-green-500">🎉 Бронирование успешно! Мы свяжемся с вами в ближайшее время.</div>`)
	} else {
		log.Printf("⚠️ [BOOKING] Отклонено (даты заняты): %s (%s - %s)\n", 
			guestName, startDateStr, endDateStr)
		fmt.Fprintf(w, `<div class="text-red-500">❌ Извините, выбранные даты уже заняты. Попробуйте другие даты.</div>`)
	}
}

// --- Получение занятых дат для календаря ---
type BookedRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// --- Структура для цен ---
type DatePrice struct {
	Date  string `json:"date"`
	Price int    `json:"price"`
}

// Получение базовой цены из БД (будни)
func getDefaultPrice(db *sql.DB) int {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = 'default_price'`).Scan(&value)
	if err != nil {
		return 3000 // Fallback
	}
	price := 3000
	fmt.Sscanf(value, "%d", &price)
	return price
}

// Получение базовой цены выходных из БД
func getDefaultPriceWeekend(db *sql.DB) int {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = 'default_price_weekend'`).Scan(&value)
	if err != nil {
		return 4000 // Fallback - выходные дороже
	}
	price := 4000
	fmt.Sscanf(value, "%d", &price)
	return price
}

// Проверка: является ли дата выходным днём (суббота или воскресенье)
func isWeekend(date time.Time) bool {
	day := date.Weekday()
	return day == time.Saturday || day == time.Sunday
}

// Получение цены для конкретной даты (с учётом будни/выходные)
func getPriceForDate(db *sql.DB, date time.Time) int {
	dateStr := date.Format("2006-01-02")
	
	// Сначала проверяем кастомную цену
	var price int
	err := db.QueryRow(`SELECT price FROM prices WHERE date = ?`, dateStr).Scan(&price)
	if err == nil {
		return price
	}
	
	// Если нет кастомной - используем базовую (будни/выходные)
	if isWeekend(date) {
		return getDefaultPriceWeekend(db)
	}
	return getDefaultPrice(db)
}

// Установка базовых цен в БД
func setDefaultPrices(db *sql.DB, weekdayPrice, weekendPrice int) error {
	_, err := db.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES ('default_price', ?)`, 
		fmt.Sprintf("%d", weekdayPrice))
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES ('default_price_weekend', ?)`, 
		fmt.Sprintf("%d", weekendPrice))
	return err
}

// Получение цен для календаря (на 3 месяца вперёд)
func handleGetPrices(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	log.Println("📖 [PRICES] Запрос на получение цен")
	
	// Получаем цены на ближайшие 90 дней
	rows, err := db.Query(`
		SELECT date, price FROM prices 
		WHERE date >= date('now') AND date <= date('now', '+90 days')
		ORDER BY date
	`)
	if err != nil {
		log.Printf("❌ [PRICES] Ошибка запроса: %v\n", err)
		http.Error(w, "Ошибка сервера", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	prices := make(map[string]int)
	for rows.Next() {
		var date string
		var price int
		if err := rows.Scan(&date, &price); err != nil {
			log.Printf("❌ [PRICES] Ошибка чтения строки: %v\n", err)
			continue
		}
		// Нормализуем дату - берём только первые 10 символов (YYYY-MM-DD)
		if len(date) > 10 {
			date = date[:10]
		}
		prices[date] = price
	}

	defaultPrice := getDefaultPrice(db)
	defaultPriceWeekend := getDefaultPriceWeekend(db)
	log.Printf("📊 [PRICES] Найдено %d цен в БД, будни: %d₽, выходные: %d₽\n", 
		len(prices), defaultPrice, defaultPriceWeekend)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"default_price":         defaultPrice,
		"default_price_weekend": defaultPriceWeekend,
		"prices":                prices,
	})
}

// Установка цены на конкретную дату или диапазон дат
func handleSetPrice(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	log.Println("📝 [PRICES] Получен запрос на установку цены")
	
	if r.Method != "POST" {
		log.Println("❌ [PRICES] Неверный метод:", r.Method)
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	var request struct {
		StartDate string `json:"start_date"`
		EndDate   string `json:"end_date"`
		Price     int    `json:"price"`
	}

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		log.Printf("❌ [PRICES] Ошибка парсинга JSON: %v\n", err)
		http.Error(w, "Неверный формат данных", http.StatusBadRequest)
		return
	}

	log.Printf("📋 [PRICES] Данные запроса: start=%s, end=%s, price=%d\n", 
		request.StartDate, request.EndDate, request.Price)

	if request.StartDate == "" || request.Price < 0 {
		log.Println("❌ [PRICES] Пустая дата или отрицательная цена")
		http.Error(w, "Укажите дату и цену", http.StatusBadRequest)
		return
	}

	// Если end_date не указан, используем start_date
	if request.EndDate == "" {
		request.EndDate = request.StartDate
	}

	// Парсим даты
	startDate, err := time.Parse("2006-01-02", request.StartDate)
	if err != nil {
		log.Printf("❌ [PRICES] Ошибка парсинга даты начала: %v\n", err)
		http.Error(w, "Неверный формат даты начала", http.StatusBadRequest)
		return
	}
	endDate, err := time.Parse("2006-01-02", request.EndDate)
	if err != nil {
		log.Printf("❌ [PRICES] Ошибка парсинга даты окончания: %v\n", err)
		http.Error(w, "Неверный формат даты окончания", http.StatusBadRequest)
		return
	}

	// Вставляем или обновляем цены для каждого дня в диапазоне
	count := 0
	errors := 0
	for d := startDate; !d.After(endDate); d = d.AddDate(0, 0, 1) {
		dateStr := d.Format("2006-01-02")
		
		// Используем INSERT OR REPLACE - работает во всех версиях SQLite
		result, err := db.Exec(`INSERT OR REPLACE INTO prices (date, price) VALUES (?, ?)`, 
			dateStr, request.Price)
		
		if err != nil {
			log.Printf("❌ [PRICES] Ошибка записи для %s: %v\n", dateStr, err)
			errors++
			continue
		}
		
		rowsAffected, _ := result.RowsAffected()
		log.Printf("✅ [PRICES] Записано: дата=%s, цена=%d₽, затронуто строк=%d\n", 
			dateStr, request.Price, rowsAffected)
		count++
	}

	log.Printf("📊 [PRICES] Итого: успешно=%d, ошибок=%d\n", count, errors)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": count > 0,
		"message": fmt.Sprintf("Цена %d₽ установлена для %d дней", request.Price, count),
	})
}

// Установка базовой цены по умолчанию
func handleSetDefaultPrice(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	log.Println("📝 [SETTINGS] Запрос на изменение базовых цен")

	if r.Method != "POST" {
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	var request struct {
		WeekdayPrice int `json:"weekday_price"`
		WeekendPrice int `json:"weekend_price"`
	}

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		log.Printf("❌ [SETTINGS] Ошибка парсинга JSON: %v\n", err)
		http.Error(w, "Неверный формат данных", http.StatusBadRequest)
		return
	}

	if request.WeekdayPrice <= 0 || request.WeekendPrice <= 0 {
		log.Println("❌ [SETTINGS] Цены должны быть больше 0")
		http.Error(w, "Цены должны быть больше 0", http.StatusBadRequest)
		return
	}

	err := setDefaultPrices(db, request.WeekdayPrice, request.WeekendPrice)
	if err != nil {
		log.Printf("❌ [SETTINGS] Ошибка сохранения: %v\n", err)
		http.Error(w, "Ошибка сохранения", http.StatusInternalServerError)
		return
	}

	log.Printf("✅ [SETTINGS] Базовые цены: будни=%d₽, выходные=%d₽\n", 
		request.WeekdayPrice, request.WeekendPrice)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Цены сохранены: будни %d₽, выходные %d₽", 
			request.WeekdayPrice, request.WeekendPrice),
	})
}

// Применение базовых цен к конкретному месяцу
func handleApplyPricesToMonth(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	log.Println("📝 [PRICES] Применение цен к месяцу")

	if r.Method != "POST" {
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	var request struct {
		Year         int `json:"year"`
		Month        int `json:"month"`
		WeekdayPrice int `json:"weekday_price"`
		WeekendPrice int `json:"weekend_price"`
	}

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		log.Printf("❌ [PRICES] Ошибка парсинга JSON: %v\n", err)
		http.Error(w, "Неверный формат данных", http.StatusBadRequest)
		return
	}

	if request.Month < 1 || request.Month > 12 {
		http.Error(w, "Неверный месяц", http.StatusBadRequest)
		return
	}

	if request.WeekdayPrice <= 0 || request.WeekendPrice <= 0 {
		http.Error(w, "Цены должны быть больше 0", http.StatusBadRequest)
		return
	}

	// Определяем первый и последний день месяца
	firstDay := time.Date(request.Year, time.Month(request.Month), 1, 0, 0, 0, 0, time.UTC)
	lastDay := firstDay.AddDate(0, 1, -1)

	count := 0
	for d := firstDay; !d.After(lastDay); d = d.AddDate(0, 0, 1) {
		dateStr := d.Format("2006-01-02")
		var price int
		if isWeekend(d) {
			price = request.WeekendPrice
		} else {
			price = request.WeekdayPrice
		}

		_, err := db.Exec(`INSERT OR REPLACE INTO prices (date, price) VALUES (?, ?)`, dateStr, price)
		if err != nil {
			log.Printf("❌ [PRICES] Ошибка записи %s: %v\n", dateStr, err)
			continue
		}
		count++
	}

	monthNames := []string{"", "Январь", "Февраль", "Март", "Апрель", "Май", "Июнь",
		"Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"}

	log.Printf("✅ [PRICES] Применено к %s %d: %d дней\n", 
		monthNames[request.Month], request.Year, count)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Цены применены к %s %d (%d дней)", 
			monthNames[request.Month], request.Year, count),
	})
}

func handleBookedDates(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	log.Println("📖 [BOOKINGS] Запрос на получение бронирований")
	
	rows, err := db.Query("SELECT start_date, end_date FROM bookings WHERE end_date >= date('now')")
	if err != nil {
		log.Printf("❌ [BOOKINGS] Ошибка запроса: %v\n", err)
		http.Error(w, "Ошибка сервера", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var bookedRanges []BookedRange
	for rows.Next() {
		var startDate, endDate string
		if err := rows.Scan(&startDate, &endDate); err != nil {
			continue
		}
		bookedRanges = append(bookedRanges, BookedRange{From: startDate, To: endDate})
	}

	log.Printf("📊 [BOOKINGS] Найдено %d бронирований\n", len(bookedRanges))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(bookedRanges)
}

// Структура для полной информации о бронировании (для админки)
type BookingInfo struct {
	ID        int    `json:"id"`
	GuestName string `json:"guest_name"`
	Contact   string `json:"contact"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	CreatedAt string `json:"created_at"`
}

// Получение полной информации о бронированиях (для админки)
func handleBookingsAdmin(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	log.Println("📖 [ADMIN] Запрос на получение бронирований")
	
	rows, err := db.Query(`
		SELECT id, guest_name, COALESCE(contact, ''), start_date, end_date, 
		       COALESCE(created_at, '') as created_at
		FROM bookings 
		WHERE end_date >= date('now')
		ORDER BY start_date ASC
	`)
	if err != nil {
		log.Printf("❌ [ADMIN] Ошибка запроса: %v\n", err)
		http.Error(w, "Ошибка сервера", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var bookings []BookingInfo
	for rows.Next() {
		var b BookingInfo
		if err := rows.Scan(&b.ID, &b.GuestName, &b.Contact, &b.StartDate, &b.EndDate, &b.CreatedAt); err != nil {
			log.Printf("❌ [ADMIN] Ошибка чтения строки: %v\n", err)
			continue
		}
		bookings = append(bookings, b)
	}

	log.Printf("📊 [ADMIN] Найдено %d бронирований\n", len(bookings))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(bookings)
}

/**
 * @brief Handles API request for visit statistics
 * @param db Database connection
 * @param w HTTP response writer
 * @param r HTTP request
 *
 * Returns visit statistics: total visits and visits by day.
 */
func handleVisitsStats(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	log.Println("📊 [VISITS] Запрос статистики посещений")

	// Get total visits
	var total int
	err := db.QueryRow("SELECT COALESCE(SUM(count), 0) FROM visits").Scan(&total)
	if err != nil {
		log.Printf("❌ [VISITS] Ошибка получения общего числа: %v\n", err)
		total = 0
	}

	// Get today's visits
	var today int
	todayDate := time.Now().Format("2006-01-02")
	err = db.QueryRow("SELECT COALESCE(count, 0) FROM visits WHERE date = ?", todayDate).Scan(&today)
	if err != nil {
		today = 0
	}

	// Get visits for the last 7 days
	rows, err := db.Query(`
		SELECT date, count FROM visits 
		WHERE date >= date('now', '-7 days')
		ORDER BY date DESC
	`)
	if err != nil {
		log.Printf("❌ [VISITS] Ошибка получения статистики по дням: %v\n", err)
		http.Error(w, "Ошибка сервера", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type DayVisit struct {
		Date  string `json:"date"`
		Count int    `json:"count"`
	}

	var days []DayVisit
	for rows.Next() {
		var d DayVisit
		if err := rows.Scan(&d.Date, &d.Count); err != nil {
			continue
		}
		days = append(days, d)
	}

	response := map[string]interface{}{
		"total": total,
		"today": today,
		"days":  days,
	}

	log.Printf("📊 [VISITS] Всего: %d, Сегодня: %d\n", total, today)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// --- Уведомления в Telegram ---

/**
 * @brief Sends a notification message to the configured Telegram chat
 * @param message Text message to send (supports HTML formatting)
 *
 * Uses bot token and chat ID from config.json.
 * Runs synchronously and logs the result.
 */
func sendTelegramNotification(message string) {
	if config.TelegramBotToken == "" || config.TelegramChatID == "" {
		log.Println("⚠️ [TELEGRAM] Токен или chat_id не настроены в config.json")
		return
	}

	apiURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage?chat_id=%s&text=%s&parse_mode=HTML",
		config.TelegramBotToken, config.TelegramChatID, url.QueryEscape(message))

	resp, err := http.Get(apiURL)
	if err != nil {
		log.Printf("❌ [TELEGRAM] Ошибка отправки: %v\n", err)
		return
	}
	defer resp.Body.Close()
	
	if resp.StatusCode == 200 {
		log.Println("✅ [TELEGRAM] Уведомление отправлено успешно")
	} else {
		log.Printf("⚠️ [TELEGRAM] Ответ API: %d\n", resp.StatusCode)
	}
}


// --- Обновленная функция main() ---
func main() {
	// Load configuration first
	config = loadConfig()

	db := initDB()
	defer db.Close()
	// Теперь передаем соединение с БД в обработчик
	http.HandleFunc("/book", func(w http.ResponseWriter, r *http.Request) {
        handleBooking(db, w, r)
    })

	// ... (обработчики static, /api/status и / остаются прежними) ...
	fs := http.FileServer(http.Dir("./static"))
	http.Handle("/static/", http.StripPrefix("/static/", fs))
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Записываем посещение (только для главной страницы, не для ресурсов)
		if r.URL.Path == "/" {
			recordVisit(db)
		}
		http.ServeFile(w, r, "index.html")
	})
	http.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		// Ваш код API status здесь (или вынесите в отдельную функцию)
	})
	
	// API для получения занятых дат
	http.HandleFunc("/api/booked-dates", func(w http.ResponseWriter, r *http.Request) {
		handleBookedDates(db, w, r)
	})

	// API для работы с ценами
	http.HandleFunc("/api/prices", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			handleGetPrices(db, w, r)
		} else if r.Method == "POST" {
			handleSetPrice(db, w, r)
		} else {
			http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		}
	})

	// API для изменения базовых цен (будни/выходные)
	http.HandleFunc("/api/default-price", func(w http.ResponseWriter, r *http.Request) {
		handleSetDefaultPrice(db, w, r)
	})

	// API для применения цен к месяцу
	http.HandleFunc("/api/apply-prices-month", func(w http.ResponseWriter, r *http.Request) {
		handleApplyPricesToMonth(db, w, r)
	})

	// --- Авторизация ---

	// Страница входа
	http.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			http.ServeFile(w, r, "login.html")
			return
		}

		if r.Method == "POST" {
			r.ParseForm()
			password := r.FormValue("password")

			if password == config.AdminPassword {
				// Создаём сессию
				token := createSession()
				http.SetCookie(w, &http.Cookie{
					Name:     "admin_session",
					Value:    token,
					Path:     "/",
					HttpOnly: true,
					MaxAge:   86400, // 24 hours
				})
				log.Printf("✅ [AUTH] Успешный вход в админку с IP: %s\n", r.RemoteAddr)
				http.Redirect(w, r, "/admin", http.StatusSeeOther)
				return
			}

			log.Printf("⚠️ [AUTH] Неудачная попытка входа с IP: %s\n", r.RemoteAddr)
			http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
			return
		}

		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	})

	// Выход
	http.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		// Delete session from server memory
		if cookie, err := r.Cookie("admin_session"); err == nil {
			sessions.Lock()
			delete(sessions.tokens, cookie.Value)
			sessions.Unlock()
		}

		// Delete cookie from browser
		http.SetCookie(w, &http.Cookie{
			Name:     "admin_session",
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
		})
		log.Printf("👋 [AUTH] Выход из админки, IP: %s\n", r.RemoteAddr)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})

	// Админ-панель для управления ценами (ЗАЩИЩЕНО)
	http.HandleFunc("/admin", authMiddleware(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "admin.html")
	}))

	// API для получения полной информации о бронированиях (ЗАЩИЩЕНО)
	http.HandleFunc("/api/admin/bookings", apiAuthMiddleware(func(w http.ResponseWriter, r *http.Request) {
		handleBookingsAdmin(db, w, r)
	}))

	// API для получения статистики посещений (ЗАЩИЩЕНО)
	http.HandleFunc("/api/admin/visits", apiAuthMiddleware(func(w http.ResponseWriter, r *http.Request) {
		handleVisitsStats(db, w, r)
	}))

	fmt.Println("Сервер запущен на http://localhost:8083")
	http.ListenAndServe(":8083", nil)

}
