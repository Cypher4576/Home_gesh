# 🐰 WhiteRabbit - Инструкция по деплою

## 📋 Требования

- Ubuntu/Debian сервер (физический или VPS)
- Домен с настроенной A-записью на IP сервера
- Открытые порты 80 и 443

---

## 🏠 Особенности домашнего сервера

Если сервер находится за роутером:

### 1. Проброс портов на роутере
В настройках роутера (обычно 192.168.1.1):
- **Порт 80** → IP сервера:80 (HTTP, нужен для Let's Encrypt)
- **Порт 443** → IP сервера:443 (HTTPS)

### 2. Динамический IP
Если у провайдера динамический IP, настройте DDNS:
- [No-IP](https://www.noip.com/) (бесплатно)
- [DuckDNS](https://www.duckdns.org/) (бесплатно)
- Или встроенный DDNS в роутере

### 3. DNS настройка
Создайте A-запись:
```
Wrabbit-gesh.ru → ваш_внешний_IP
```

---

## 🚀 Установка

### Шаг 1: Подготовка сервера

```bash
# Скопируйте файлы на сервер
scp -r deploy/* user@server:/tmp/whiterabbit-install/

# Подключитесь к серверу
ssh user@server

# Запустите установку
cd /tmp/whiterabbit-install
sudo chmod +x install.sh
sudo ./install.sh Wrabbit-gesh.ru
```

### Шаг 2: Сборка приложения

На машине разработки:
```bash
cd /home/roman/go_dir/home_gesh

# Сборка бинарника для Linux
CGO_ENABLED=1 GOOS=linux GOARCH=amd64 go build -o whiterabbit home_server_gesh.go
```

### Шаг 3: Копирование файлов

```bash
# Создайте архив
tar -czf whiterabbit.tar.gz \
    whiterabbit \
    index.html \
    admin.html \
    login.html \
    static/

# Скопируйте на сервер
scp whiterabbit.tar.gz user@server:/tmp/

# На сервере
ssh user@server
sudo tar -xzf /tmp/whiterabbit.tar.gz -C /opt/whiterabbit
```

### Шаг 4: Настройка конфига

```bash
# Создайте config.json на сервере (НЕ копируйте с dev-машины!)
sudo nano /opt/whiterabbit/config.json
```

Содержимое:
```json
{
    "admin_password": "ВАШ_НАДЕЖНЫЙ_ПАРОЛЬ",
    "telegram_bot_token": "ваш_токен",
    "telegram_chat_id": "ваш_chat_id",
    "session_secret": "случайная_строка_32_символа"
}
```

### Шаг 5: Права и запуск

```bash
# Права
sudo chown -R whiterabbit:whiterabbit /opt/whiterabbit
sudo chmod 600 /opt/whiterabbit/config.json

# Запуск
sudo systemctl enable --now whiterabbit
sudo systemctl enable --now caddy

# Проверка
sudo systemctl status whiterabbit
sudo systemctl status caddy
```

---

## 🔧 Полезные команды

### Логи приложения
```bash
sudo journalctl -u whiterabbit -f
```

### Логи Caddy
```bash
sudo journalctl -u caddy -f
# или
sudo tail -f /var/log/caddy/whiterabbit.log
```

### Перезапуск
```bash
sudo systemctl restart whiterabbit
sudo systemctl restart caddy
```

### Обновление приложения
```bash
# 1. Собрать новый бинарник
# 2. Скопировать на сервер
scp whiterabbit user@server:/tmp/

# 3. На сервере
sudo systemctl stop whiterabbit
sudo cp /tmp/whiterabbit /opt/whiterabbit/
sudo chown whiterabbit:whiterabbit /opt/whiterabbit/whiterabbit
sudo systemctl start whiterabbit
```

---

## 🛡️ Безопасность

### Что уже настроено:
- ✅ HTTPS через Caddy + Let's Encrypt
- ✅ Авторизация на админку
- ✅ Rate limiting (10 бронирований/час с одного IP)
- ✅ Секреты в config.json (не в коде)
- ✅ Security headers в Caddy

### Рекомендации:
- 🔐 Используйте сложный пароль (минимум 12 символов)
- 🔄 Регулярно делайте бэкап `booking.db`
- 🔒 Настройте файрвол (ufw):
  ```bash
  sudo ufw allow 22/tcp   # SSH
  sudo ufw allow 80/tcp   # HTTP
  sudo ufw allow 443/tcp  # HTTPS
  sudo ufw enable
  ```

---

## 🗄️ Бэкап базы данных

### Ручной бэкап
```bash
sudo /opt/whiterabbit/backup.sh
```

### Автоматический бэкап (cron)

```bash
# Скопируйте скрипт
sudo cp backup.sh /opt/whiterabbit/
sudo chmod +x /opt/whiterabbit/backup.sh

# Настройте cron (от root)
sudo crontab -e
```

Добавьте строки:
```cron
# Бэкап каждый день в 3:00 ночи
0 3 * * * /opt/whiterabbit/backup.sh >> /opt/whiterabbit/backups/cron.log 2>&1

# Бэкап каждые 6 часов (для параноиков 😄)
0 */6 * * * /opt/whiterabbit/backup.sh >> /opt/whiterabbit/backups/cron.log 2>&1
```

### Что делает скрипт:
- ✅ Создаёт консистентный бэкап через sqlite3
- ✅ Сжимает в .gz (экономия места)
- ✅ Хранит последние 30 дней
- ✅ Автоматически удаляет старые бэкапы
- ✅ Ведёт лог операций

### Восстановление из бэкапа
```bash
# Остановить сервис
sudo systemctl stop whiterabbit

# Распаковать бэкап
gunzip -c /opt/whiterabbit/backups/booking_20260120_030000.db.gz > /tmp/restore.db

# Заменить текущую БД
sudo cp /tmp/restore.db /opt/whiterabbit/booking.db
sudo chown whiterabbit:whiterabbit /opt/whiterabbit/booking.db

# Запустить сервис
sudo systemctl start whiterabbit
```

### Бэкап на внешний сервер (опционально)
```bash
# Добавить в cron после локального бэкапа
0 4 * * * rsync -az /opt/whiterabbit/backups/ user@backup-server:/backups/whiterabbit/
```

---

## ❓ Troubleshooting

### Caddy не получает сертификат
- Проверьте, что порт 80 открыт и проброшен
- Проверьте DNS: `dig Wrabbit-gesh.ru`
- Проверьте логи: `sudo journalctl -u caddy`

### Приложение не запускается
- Проверьте права: `ls -la /opt/whiterabbit/`
- Проверьте config.json: `sudo cat /opt/whiterabbit/config.json`
- Проверьте логи: `sudo journalctl -u whiterabbit`

### 502 Bad Gateway
- Приложение не запущено или упало
- Проверьте: `sudo systemctl status whiterabbit`

---

🐰 *"Кролик в продакшене!"*

