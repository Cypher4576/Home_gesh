#!/bin/bash
# =============================================================================
# 🚀 WhiteRabbit - Deploy Script
# =============================================================================
# Builds and deploys the application to the server
# Run from the project directory
# =============================================================================

set -e

APP_NAME="whiterabbit"
APP_DIR="/opt/whiterabbit"
BUILD_DIR="./build"

echo "🐰 WhiteRabbit - Деплой"
echo "======================"

# =============================================================================
# 1. Build
# =============================================================================
echo ""
echo "🔨 [1/4] Сборка приложения..."
mkdir -p $BUILD_DIR

# Build for Linux (if developing on another OS)
CGO_ENABLED=1 GOOS=linux GOARCH=amd64 go build -o $BUILD_DIR/$APP_NAME home_server_gesh.go

echo "✅ Бинарник собран: $BUILD_DIR/$APP_NAME"

# =============================================================================
# 2. Prepare files
# =============================================================================
echo ""
echo "📦 [2/4] Подготовка файлов..."

cp index.html $BUILD_DIR/
cp admin.html $BUILD_DIR/
cp login.html $BUILD_DIR/
cp -r static $BUILD_DIR/ 2>/dev/null || mkdir -p $BUILD_DIR/static

# Don't copy config.json - it should be configured on server!
if [ ! -f $BUILD_DIR/config.json ]; then
    echo ""
    echo "⚠️  config.json не скопирован (безопасность!)"
    echo "   Создайте его на сервере вручную."
fi

echo "✅ Файлы подготовлены"

# =============================================================================
# 3. Create archive
# =============================================================================
echo ""
echo "📁 [3/4] Создание архива..."
ARCHIVE="whiterabbit-$(date +%Y%m%d-%H%M%S).tar.gz"
tar -czf $ARCHIVE -C $BUILD_DIR .
echo "✅ Архив создан: $ARCHIVE"

# =============================================================================
# 4. Deploy instructions
# =============================================================================
echo ""
echo "🚀 [4/4] Инструкции по деплою:"
echo ""
echo "1. Скопируйте архив на сервер:"
echo "   scp $ARCHIVE user@server:/tmp/"
echo ""
echo "2. На сервере распакуйте:"
echo "   sudo tar -xzf /tmp/$ARCHIVE -C $APP_DIR"
echo "   sudo chown -R whiterabbit:whiterabbit $APP_DIR"
echo ""
echo "3. Перезапустите сервис:"
echo "   sudo systemctl restart whiterabbit"
echo ""
echo "4. Проверьте статус:"
echo "   sudo systemctl status whiterabbit"
echo "   sudo journalctl -u whiterabbit -f"
echo ""
echo "✅ Готово к деплою!"










