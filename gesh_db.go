package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	_ "github.com/mattn/go-sqlite3"
)

const dbPath = "./booking.db"

func main() {
	if len(os.Args) < 2 {
		printHelp()
		return
	}

	command := strings.ToLower(os.Args[1])

	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		log.Fatal("❌ Ошибка открытия БД:", err)
	}
	defer db.Close()

	switch command {
	case "show":
		showDB(db)
	case "clear":
		clearDB(db)
	case "del", "delete":
		if len(os.Args) < 3 {
			fmt.Println("❌ Укажите ID записи для удаления")
			fmt.Println("   Пример: gesh_db del 1")
			return
		}
		id, err := strconv.Atoi(os.Args[2])
		if err != nil {
			fmt.Println("❌ ID должен быть числом")
			return
		}
		deleteBooking(db, id)
	case "del-price":
		if len(os.Args) < 3 {
			fmt.Println("❌ Укажите дату для удаления цены")
			fmt.Println("   Пример: gesh_db del-price 2026-01-15")
			return
		}
		deletePrice(db, os.Args[2])
	case "help", "-h", "--help":
		printHelp()
	default:
		fmt.Printf("❌ Неизвестная команда: %s\n\n", command)
		printHelp()
	}
}

func printHelp() {
	fmt.Println(`
╔═══════════════════════════════════════════════════════════════╗
║                    🏡 GESH_DB - Утилита БД                    ║
╠═══════════════════════════════════════════════════════════════╣
║  Использование: go run gesh_db.go <команда> [аргументы]       ║
╠═══════════════════════════════════════════════════════════════╣
║  КОМАНДЫ:                                                     ║
║                                                               ║
║  show              Показать все записи в БД (включая визиты)  ║
║  clear             Очистить всю БД (удалить все данные)       ║
║  del <id>          Удалить бронирование по ID                 ║
║  del-price <дата>  Удалить кастомную цену (формат YYYY-MM-DD) ║
║  help              Показать эту справку                       ║
║                                                               ║
╠═══════════════════════════════════════════════════════════════╣
║  ПРИМЕРЫ:                                                     ║
║                                                               ║
║  go run gesh_db.go show                                       ║
║  go run gesh_db.go del 5                                      ║
║  go run gesh_db.go del-price 2026-01-15                       ║
║  go run gesh_db.go clear                                      ║
╚═══════════════════════════════════════════════════════════════╝
`)
}

// ==================== SHOW ====================
func showDB(db *sql.DB) {
	fmt.Println("\n" + strings.Repeat("=", 120))
	fmt.Println("📊 СОДЕРЖИМОЕ БАЗЫ ДАННЫХ")
	fmt.Println(strings.Repeat("=", 120))

	// БРОНИРОВАНИЯ
	fmt.Println("\n📅 ТАБЛИЦА: bookings")
	fmt.Println(strings.Repeat("-", 120))

	rows, err := db.Query(`
		SELECT id, guest_name, COALESCE(contact, '-'), start_date, end_date, 
		       COALESCE(total_price, 0), COALESCE(created_at, '-') 
		FROM bookings 
		ORDER BY id DESC
	`)
	if err != nil {
		log.Printf("⚠️ Ошибка чтения bookings: %v\n", err)
	} else {
		defer rows.Close()

		fmt.Printf("│ %-4s │ %-15s │ %-18s │ %-12s │ %-12s │ %-10s │ %-19s │\n",
			"ID", "Имя", "Контакт", "Заезд", "Выезд", "Сумма", "Создано")
		fmt.Println(strings.Repeat("-", 120))

		count := 0
		for rows.Next() {
			var id, totalPrice int
			var guestName, contact, startDate, endDate, createdAt string
			if err := rows.Scan(&id, &guestName, &contact, &startDate, &endDate, &totalPrice, &createdAt); err != nil {
				continue
			}

			if len(guestName) > 15 {
				guestName = guestName[:12] + "..."
			}
			if len(contact) > 18 {
				contact = contact[:15] + "..."
			}
			if len(startDate) > 10 {
				startDate = startDate[:10]
			}
			if len(endDate) > 10 {
				endDate = endDate[:10]
			}
			if len(createdAt) > 19 {
				createdAt = createdAt[:19]
			}

			priceStr := fmt.Sprintf("%d₽", totalPrice)
			fmt.Printf("│ %-4d │ %-15s │ %-18s │ %-12s │ %-12s │ %-10s │ %-19s │\n",
				id, guestName, contact, startDate, endDate, priceStr, createdAt)
			count++
		}

		if count == 0 {
			fmt.Println("│ (пусто)                                                                                                              │")
		}
		fmt.Println(strings.Repeat("-", 120))
		fmt.Printf("Всего записей: %d\n", count)
	}

	// ЦЕНЫ
	fmt.Println("\n💰 ТАБЛИЦА: prices")
	fmt.Println(strings.Repeat("-", 50))

	rowsPrices, err := db.Query(`SELECT date, price FROM prices ORDER BY date ASC`)
	if err != nil {
		log.Printf("⚠️ Ошибка чтения prices: %v\n", err)
	} else {
		defer rowsPrices.Close()

		fmt.Printf("│ %-20s │ %-15s │\n", "Дата", "Цена (₽)")
		fmt.Println(strings.Repeat("-", 50))

		count := 0
		for rowsPrices.Next() {
			var date string
			var price int
			if err := rowsPrices.Scan(&date, &price); err != nil {
				continue
			}
			if len(date) > 10 {
				date = date[:10]
			}
			fmt.Printf("│ %-20s │ %15d │\n", date, price)
			count++
		}

		if count == 0 {
			fmt.Println("│ (пусто)                                        │")
		}
		fmt.Println(strings.Repeat("-", 50))
		fmt.Printf("Всего записей: %d\n", count)
	}

	// НАСТРОЙКИ
	fmt.Println("\n⚙️ ТАБЛИЦА: settings")
	fmt.Println(strings.Repeat("-", 50))

	rowsSettings, err := db.Query(`SELECT key, value FROM settings ORDER BY key`)
	if err != nil {
		log.Printf("⚠️ Ошибка чтения settings: %v\n", err)
	} else {
		defer rowsSettings.Close()

		fmt.Printf("│ %-20s │ %-20s │\n", "Ключ", "Значение")
		fmt.Println(strings.Repeat("-", 50))

		count := 0
		for rowsSettings.Next() {
			var key, value string
			if err := rowsSettings.Scan(&key, &value); err != nil {
				continue
			}
			fmt.Printf("│ %-20s │ %-20s │\n", key, value)
			count++
		}

		if count == 0 {
			fmt.Println("│ (пусто)                                        │")
		}
		fmt.Println(strings.Repeat("-", 50))
		fmt.Printf("Всего записей: %d\n", count)
	}

	// ПОСЕЩЕНИЯ
	fmt.Println("\n👁️ ТАБЛИЦА: visits (статистика посещений)")
	fmt.Println(strings.Repeat("-", 60))

	// Общее число посещений
	var total int
	err = db.QueryRow("SELECT COALESCE(SUM(count), 0) FROM visits").Scan(&total)
	if err != nil {
		total = 0
	}
	fmt.Printf("📊 Всего посещений за всё время: %d\n\n", total)

	rowsVisits, err := db.Query(`SELECT date, count FROM visits ORDER BY date DESC LIMIT 30`)
	if err != nil {
		log.Printf("⚠️ Ошибка чтения visits: %v\n", err)
	} else {
		defer rowsVisits.Close()

		fmt.Printf("│ %-15s │ %-15s │\n", "Дата", "Посещений")
		fmt.Println(strings.Repeat("-", 60))

		count := 0
		for rowsVisits.Next() {
			var date string
			var visitCount int
			if err := rowsVisits.Scan(&date, &visitCount); err != nil {
				continue
			}
			if len(date) > 10 {
				date = date[:10]
			}
			fmt.Printf("│ %-15s │ %15d │\n", date, visitCount)
			count++
		}

		if count == 0 {
			fmt.Println("│ (пока нет посещений)                                     │")
		}
		fmt.Println(strings.Repeat("-", 60))
		fmt.Printf("Показано последних записей: %d\n", count)
	}

	fmt.Println("\n" + strings.Repeat("=", 120))
}

// ==================== CLEAR ====================
func clearDB(db *sql.DB) {
	fmt.Println("🗑️  Очистка базы данных...")
	fmt.Print("⚠️  Вы уверены? Все данные будут удалены! (y/N): ")

	var confirm string
	fmt.Scanln(&confirm)

	if strings.ToLower(confirm) != "y" && strings.ToLower(confirm) != "yes" {
		fmt.Println("❌ Отменено")
		return
	}

	// Удаляем и пересоздаём таблицы
	db.Exec("DROP TABLE IF EXISTS bookings")
	db.Exec("DROP TABLE IF EXISTS prices")
	db.Exec("DROP TABLE IF EXISTS settings")
	db.Exec("DROP TABLE IF EXISTS visits")

	// Создаём таблицы заново
	db.Exec(`
		CREATE TABLE IF NOT EXISTS bookings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			guest_name TEXT,
			contact TEXT,
			start_date DATE,
			end_date DATE,
			total_price INTEGER DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)
	`)
	fmt.Println("✅ Таблица bookings: пересоздана")

	db.Exec(`
		CREATE TABLE IF NOT EXISTS prices (
			date DATE PRIMARY KEY,
			price INTEGER DEFAULT 3000
		)
	`)
	fmt.Println("✅ Таблица prices: пересоздана")

	db.Exec(`
		CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT
		)
	`)
	db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES ('default_price', '3000')`)
	db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES ('default_price_weekend', '4000')`)
	fmt.Println("✅ Таблица settings: пересоздана (будни: 3000₽, выходные: 4000₽)")

	db.Exec(`
		CREATE TABLE IF NOT EXISTS visits (
			date DATE PRIMARY KEY,
			count INTEGER DEFAULT 0
		)
	`)
	fmt.Println("✅ Таблица visits: пересоздана")

	fmt.Println("🎉 База данных очищена!")
}

// ==================== DELETE BOOKING ====================
func deleteBooking(db *sql.DB, id int) {
	// Сначала проверим, существует ли запись
	var guestName, startDate, endDate string
	err := db.QueryRow(`SELECT guest_name, start_date, end_date FROM bookings WHERE id = ?`, id).
		Scan(&guestName, &startDate, &endDate)

	if err != nil {
		fmt.Printf("❌ Бронирование с ID %d не найдено\n", id)
		return
	}

	// Показываем что будет удалено
	if len(startDate) > 10 {
		startDate = startDate[:10]
	}
	if len(endDate) > 10 {
		endDate = endDate[:10]
	}
	fmt.Printf("📋 Найдено: #%d - %s (%s → %s)\n", id, guestName, startDate, endDate)
	fmt.Print("⚠️  Удалить эту запись? (y/N): ")

	var confirm string
	fmt.Scanln(&confirm)

	if strings.ToLower(confirm) != "y" && strings.ToLower(confirm) != "yes" {
		fmt.Println("❌ Отменено")
		return
	}

	result, err := db.Exec(`DELETE FROM bookings WHERE id = ?`, id)
	if err != nil {
		fmt.Printf("❌ Ошибка удаления: %v\n", err)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected > 0 {
		fmt.Printf("✅ Бронирование #%d удалено\n", id)
	} else {
		fmt.Printf("❌ Бронирование с ID %d не найдено\n", id)
	}
}

// ==================== DELETE PRICE ====================
func deletePrice(db *sql.DB, date string) {
	// Проверяем существует ли цена
	var price int
	err := db.QueryRow(`SELECT price FROM prices WHERE date = ? OR date LIKE ?`, date, date+"%").Scan(&price)

	if err != nil {
		fmt.Printf("❌ Цена для даты %s не найдена\n", date)
		return
	}

	fmt.Printf("📋 Найдено: %s - %d₽\n", date, price)
	fmt.Print("⚠️  Удалить эту цену? (будет использоваться базовая) (y/N): ")

	var confirm string
	fmt.Scanln(&confirm)

	if strings.ToLower(confirm) != "y" && strings.ToLower(confirm) != "yes" {
		fmt.Println("❌ Отменено")
		return
	}

	result, err := db.Exec(`DELETE FROM prices WHERE date = ? OR date LIKE ?`, date, date+"%")
	if err != nil {
		fmt.Printf("❌ Ошибка удаления: %v\n", err)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected > 0 {
		fmt.Printf("✅ Цена для %s удалена\n", date)
	}
}

