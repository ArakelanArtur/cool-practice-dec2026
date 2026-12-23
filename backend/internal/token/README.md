# JWT (#5)

Модуль выпускает JWT с подписью HS256 и проверяет подпись, алгоритм,
обязательный срок действия и поля пользователя. Срок жизни — 6 часов
(`token.ExpiresIn == 21600`). Токен содержит `id`, `username`, `privileges`,
`password_version`, `iat` и `exp`, но не пароль.

Перед запуском приложения задайте случайный секрет длиной не менее 32 байт
в переменной окружения `JWT_SECRET`. Например, для локальной разработки:

```bash
export JWT_SECRET="$(openssl rand -hex 32)"
```

Не коммитьте секрет. Для действующих сессий на всех экземплярах сервера
нужен один и тот же секрет.

Подключение в будущих обработчиках:

```go
jwtManager, err := token.NewFromEnv()
if err != nil {
    return err
}
authService := service.NewAuthService(jwtManager, users)

// После проверки пароля и загрузки пользователя из БД:
signed, err := jwtManager.Issue(schemas.TokenClaims{
    ID: user.ID,
    Username: user.Username,
    Privileges: user.Privileges,
    PasswordVersion: user.PasswordVersion,
})
```

В ответе login используются `signed` и `token.ExpiresIn`. Проверка актуальности
версии пароля и прав остаётся в `service.AuthService`: сама подпись JWT
не подтверждает, что запись пользователя в БД не изменилась.

Тесты (из каталога backend):

```bash
go test ./internal/token -v
```
