#!/bin/bash
# =============================================================================
# 🗄️ WhiteRabbit - Backup Script
# =============================================================================
# Автоматическое резервное копирование базы данных
# Хранит последние N бэкапов, удаляет старые
# =============================================================================

# Настройки
APP_DIR="/opt/whiterabbit"
BACKUP_DIR="/opt/whiterabbit/backups"
DB_FILE="booking.db"
KEEP_DAYS=30  # Хранить бэкапы за последние N дней

# Создаём папку для бэкапов
mkdir -p "$BACKUP_DIR"

# Имя файла с датой и временем
TIMESTAMP=$(date +%Y%m%d_%H%M%S)
BACKUP_FILE="$BACKUP_DIR/booking_$TIMESTAMP.db"

# Копируем базу данных
# Используем sqlite3 .backup для консистентности (если БД используется)
if command -v sqlite3 &> /dev/null; then
    sqlite3 "$APP_DIR/$DB_FILE" ".backup '$BACKUP_FILE'"
else
    # Если sqlite3 не установлен, просто копируем файл
    cp "$APP_DIR/$DB_FILE" "$BACKUP_FILE"
fi

# Сжимаем бэкап
gzip "$BACKUP_FILE"
BACKUP_FILE="$BACKUP_FILE.gz"

# Проверяем успешность
if [ -f "$BACKUP_FILE" ]; then
    SIZE=$(du -h "$BACKUP_FILE" | cut -f1)
    echo "✅ Бэкап создан: $BACKUP_FILE ($SIZE)"
    
    # Логируем
    echo "$(date '+%Y-%m-%d %H:%M:%S') - Backup created: $BACKUP_FILE ($SIZE)" >> "$BACKUP_DIR/backup.log"
else
    echo "❌ Ошибка создания бэкапа!"
    echo "$(date '+%Y-%m-%d %H:%M:%S') - BACKUP FAILED!" >> "$BACKUP_DIR/backup.log"
    exit 1
fi

# Удаляем старые бэкапы (старше KEEP_DAYS дней)
echo "🧹 Удаление бэкапов старше $KEEP_DAYS дней..."
find "$BACKUP_DIR" -name "booking_*.db.gz" -type f -mtime +$KEEP_DAYS -delete

# Показываем статистику
BACKUP_COUNT=$(ls -1 "$BACKUP_DIR"/booking_*.db.gz 2>/dev/null | wc -l)
TOTAL_SIZE=$(du -sh "$BACKUP_DIR" 2>/dev/null | cut -f1)
echo "📊 Всего бэкапов: $BACKUP_COUNT, Размер папки: $TOTAL_SIZE"










