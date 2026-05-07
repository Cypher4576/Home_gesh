#!/bin/bash
# =============================================================================
# 🏠 WhiteRabbit - Installation Script
# =============================================================================
# This script installs all dependencies and configures the server
# Run as root or with sudo
# =============================================================================

set -e

echo "🐰 WhiteRabbit - Установка сервера бронирования"
echo "================================================"

# Check if running as root
if [ "$EUID" -ne 0 ]; then 
    echo "❌ Запустите скрипт с sudo: sudo ./install.sh"
    exit 1
fi

APP_USER="whiterabbit"
APP_DIR="/opt/whiterabbit"
DOMAIN="${1:-Wrabbit-gesh.ru}"

echo ""
echo "📋 Параметры установки:"
echo "   Пользователь: $APP_USER"
echo "   Директория:   $APP_DIR"
echo "   Домен:        $DOMAIN"
echo ""
read -p "Продолжить? (y/N): " confirm
if [[ ! "$confirm" =~ ^[Yy]$ ]]; then
    echo "❌ Отменено"
    exit 0
fi

# =============================================================================
# 1. Update system
# =============================================================================
echo ""
echo "📦 [1/6] Обновление системы..."
apt update && apt upgrade -y

# =============================================================================
# 2. Install Go
# =============================================================================
echo ""
echo "🔧 [2/6] Установка Go..."
if ! command -v go &> /dev/null; then
    GO_VERSION="1.21.5"
    wget -q "https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz" -O /tmp/go.tar.gz
    rm -rf /usr/local/go
    tar -C /usr/local -xzf /tmp/go.tar.gz
    rm /tmp/go.tar.gz
    
    # Add to PATH for all users
    echo 'export PATH=$PATH:/usr/local/go/bin' > /etc/profile.d/go.sh
    source /etc/profile.d/go.sh
    echo "✅ Go $(go version) установлен"
else
    echo "✅ Go уже установлен: $(go version)"
fi

# =============================================================================
# 3. Install Caddy
# =============================================================================
echo ""
echo "🌐 [3/6] Установка Caddy..."
if ! command -v caddy &> /dev/null; then
    apt install -y debian-keyring debian-archive-keyring apt-transport-https curl
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' > /etc/apt/sources.list.d/caddy-stable.list
    apt update
    apt install -y caddy
    echo "✅ Caddy установлен"
else
    echo "✅ Caddy уже установлен"
fi

# =============================================================================
# 4. Create application user and directory
# =============================================================================
echo ""
echo "👤 [4/6] Создание пользователя и директории..."
if ! id "$APP_USER" &>/dev/null; then
    useradd -r -s /bin/false $APP_USER
    echo "✅ Пользователь $APP_USER создан"
else
    echo "✅ Пользователь $APP_USER уже существует"
fi

mkdir -p $APP_DIR
mkdir -p $APP_DIR/static

# =============================================================================
# 5. Configure Caddy
# =============================================================================
echo ""
echo "⚙️ [5/6] Настройка Caddy..."
cat > /etc/caddy/Caddyfile << EOF
# WhiteRabbit Booking System
$DOMAIN {
    reverse_proxy localhost:8083
    
    # Security headers
    header {
        X-Content-Type-Options nosniff
        X-Frame-Options DENY
        X-XSS-Protection "1; mode=block"
        Referrer-Policy strict-origin-when-cross-origin
    }
    
    # Logging
    log {
        output file /var/log/caddy/whiterabbit.log
        format json
    }
}

# Redirect www to non-www
www.$DOMAIN {
    redir https://$DOMAIN{uri} permanent
}
EOF

mkdir -p /var/log/caddy
chown caddy:caddy /var/log/caddy

echo "✅ Caddy настроен для домена $DOMAIN"

# =============================================================================
# 6. Create systemd service
# =============================================================================
echo ""
echo "🔄 [6/6] Создание systemd сервиса..."
cat > /etc/systemd/system/whiterabbit.service << EOF
[Unit]
Description=WhiteRabbit Booking Server
After=network.target

[Service]
Type=simple
User=$APP_USER
Group=$APP_USER
WorkingDirectory=$APP_DIR
ExecStart=$APP_DIR/whiterabbit
Restart=always
RestartSec=5

# Security hardening
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$APP_DIR

# Environment
Environment=GIN_MODE=release

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
echo "✅ Systemd сервис создан"

# =============================================================================
# Done!
# =============================================================================
echo ""
echo "================================================"
echo "✅ Установка завершена!"
echo "================================================"
echo ""
echo "📝 Следующие шаги:"
echo ""
echo "1. Скопируйте файлы приложения в $APP_DIR:"
echo "   - whiterabbit (скомпилированный бинарник)"
echo "   - config.json"
echo "   - index.html, admin.html, login.html"
echo "   - static/ (папка со статикой)"
echo ""
echo "2. Настройте права:"
echo "   sudo chown -R $APP_USER:$APP_USER $APP_DIR"
echo ""
echo "3. Настройте роутер:"
echo "   - Проброс порта 80 → IP сервера:80"
echo "   - Проброс порта 443 → IP сервера:443"
echo ""
echo "4. Настройте DNS:"
echo "   - A-запись $DOMAIN → ваш внешний IP"
echo "   (или DDNS если IP динамический)"
echo ""
echo "5. Запустите сервисы:"
echo "   sudo systemctl enable --now whiterabbit"
echo "   sudo systemctl enable --now caddy"
echo ""
echo "🐰 Удачи!"










