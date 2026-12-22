# контракт api

базовые параметры:

- base url: `/api/v1`
- авторизация: заголовок `Authorization: Bearer <token>`; на защищенных эндпоинтах при отсутствии, невалидности или истечении токена — `http 401`
- токен — обязательно jwt; payload: id, username, privileges (без пароля) + номер версии пароля (`password_version`), необходимый для инвалидации сессий после смены пароля
- время жизни сессии (токена) — 6 часов (`expires_in: 21600`), далее повторная авторизация
- любая ошибка возвращается в едином формате:

```json
{"error": "<текст ошибки>"}
```

- лимиты полей (валидация на бэке, нарушение — `http 400`):
  - username: 3–32 символа;
  - password: 8–72 **байта** (72 — это байты bcrypt, не символы: кириллица занимает 2 байта на символ и длинный кириллический пароль молча обрежется — валидировать `len()` в байтах);
  - email: валидный email, до 254 символов;
  - text сообщения: 1–4000 символов;
  - title чата: 1–64 символа.

---

## сущности

### пользователь (users)

| поле | тип | описание |
|---|---|---|
| id | integer | первичный ключ |
| username | string | уникальное, 3–32 символа |
| password | string | только хеш в бд (bcrypt/argon2), plaintext не сохраняется и не отдается |
| email | string | уникальная почта |
| registered_at | timestamp | дата регистрации |
| privileges | integer | `0` — обычный пользователь, `1` — админ |
| password_version | integer | номер версии пароля; увеличивается при каждой смене пароля; несовпадение с токеном → сессия невалидна |

админ сбрасывает пароль юзера → `password_version` повышается → все сессии юзера умирают. это и есть механизм инвалидации.

### чат (chats)

| поле | тип | описание |
|---|---|---|
| id | integer | первичный ключ |
| title | string, nullable | отображаемое название; для `private` необязательно (фронт рисует имя собеседника) |
| created_at | timestamp | дата создания |
| type | enum | `private` (личный) или `group` (групповой) |
| owner_id | integer | создатель чата (fk → users.id); только он управляет чужими участниками |

### связь "чаты + пользователи" (chat_members)

| поле | тип | описание |
|---|---|---|
| chat_id | integer | fk → chats.id |
| user_id | integer | fk → users.id |

- строки в `chat_members` пишет только бэк — при создании чата и через эндпоинты управления участниками; отдельно роли в таблице не хранятся (права определяются через `owner_id` чата);
- проверка «в private-чате ровно два участника» — в приложении внутри транзакции, без бд-триггеров;
- правило доступа: нет записи, связывающей пользователя с чатом, → при доступе к чату или его сообщениям `http 403`.

**общее правило чистки** (вызывается из двух мест — `delete /users` и выхода из чата): после удаления участника любой private-чат с оставшимся числом участников < 2 удаляется целиком (вместе с сообщениями).

### сообщение (messages)

| поле | тип | описание |
|---|---|---|
| id | integer | первичный ключ |
| chat_id | integer | fk → chats.id |
| user_id | integer | айди отправителя (fk → users.id), берется из токена; без него фронт не нарисует бабблы и нельзя проверить «автор или админ» |
| sent_at | timestamp | дата и время отправки |
| edited_at | timestamp, nullable | `null` — не редактировалось; timestamp — было; фронт по нему рисует маркер «изменено» |
| text | string | текст сообщения, 1–4000 символов |

---

## эндпоинты: пользователи

### post /users

общий эндпоинт: самостоятельная регистрация и ручное создание юзеров админом.

логика:

- доступен без заголовка авторизации;
- обязательные поля тела: `username`, `password`, `email`; не хватает — `http 400`;
- **без токена или с токеном прав 0 сервер игнорирует `privileges` из тела и ставит `0`** (с токеном прав 0 — как без токена) — иначе любой регистрируется админом;
- только с токеном админа (privileges 1) можно передать `privileges` и создать админа;
- username или email заняты — `http 409`;
- пароль при записи хешируется.

сценарии:

```json
// запрос (самостоятельная регистрация; privileges в теле будет проигнорирован)
post /api/v1/users
content-type: application/json

{
  "username": "ivan",
  "password": "plaintext-password",
  "email": "ivan@example.com"
}
```

```json
// ответ 201
{
  "id": 42,
  "username": "ivan",
  "email": "ivan@example.com",
  "privileges": 0,
  "registered_at": "2025-01-01t12:00:00z"
}
```

```json
// ответ 400 (не хватает поля)
{"error": "missing required field: email"}
```

```json
// ответ 409
{"error": "username already taken"}
```

### post /auth/login

выпуск jwt-токена по имени пользователя и паролю.

логика:

- обязательные поля тела: `username`, `password`; не хватает — `http 400`;
- юзера нет в бд — `http 401` (наличие юзера обязательно сверять с базой данных);
- хеш пароля не совпал — `http 401`;
- успех — jwt (id, username, privileges, password_version), срок жизни 6 часов; вместе с токеном возвращается `user`, чтобы фронт не декодировал jwt руками при обновлении страницы.

сценарии:

```json
// запрос
post /api/v1/auth/login
content-type: application/json

{
  "username": "ivan",
  "password": "plaintext-password"
}
```

```json
// ответ 200
{
  "token": "<jwt>",
  "expires_in": 21600,
  "user": {
    "id": 42,
    "username": "ivan",
    "email": "ivan@example.com",
    "privileges": 0
  }
}
```

```json
// ответ 401 (юзера нет в бд или неверный пароль)
{"error": "invalid credentials"}
```

```json
// ответ 400
{"error": "missing required field: password"}
```

### get /users

список всех пользователей — **всем авторизованным, не только админу**: иначе фронт не может показать, кому писать, а препод не знает юзернеймы из seed.

- email в списке видит только админ; обычному юзеру — id, username, privileges.

сценарии:

```json
// запрос
get /api/v1/users

// ответ 200 (обычный юзер)
[
  {"id": 1, "username": "admin", "privileges": 1},
  {"id": 42, "username": "ivan", "privileges": 0}
]
```

```json
// ответ 200 (админ)
[
  {"id": 1, "username": "admin", "email": "admin@example.com", "privileges": 1},
  {"id": 42, "username": "ivan", "email": "ivan@example.com", "privileges": 0}
]
```

```json
// ответ 401
{"error": "unauthorized"}
```

### get /users?id=x

- без параметров — `http 400`;
- не найден — `http 404`;
- найден: свой профиль или админ — полный (`id`, `username`, `email`, `privileges`); чужой — сокращенный (`id`, `username`, `privileges`) — email чужого юзера не светим.

сценарии:

```json
// запрос
get /api/v1/users?id=42

// ответ 200 (свой профиль или админ)
{"id": 42, "username": "ivan", "email": "ivan@example.com", "privileges": 0}
```

```json
// ответ 200 (чужой профиль, права 0)
{"id": 42, "username": "ivan", "privileges": 0}
```

```json
// ответ 400 (нет id)
{"error": "missing required parameter: id"}
```

```json
// ответ 404
{"error": "user not found"}
```

### patch /users?id=x

изменение username, password или email.

- без параметров — `http 400`;
- не свой id при правах 0 — `http 403`;
- не найден — `http 404`;
- **`privileges` принимается только при админ-токене, иначе игнорируется** (без админ-токена поле молча выбрасывается, попытка самоповышения невозможна);
- username/email заняты другим юзером — `http 409`;
- изменен пароль → повысить `password_version` в бд (все старые сессии умирают);
- юзер менял **свой** пароль → вернуть новый токен.

сценарии:

```json
// запрос (смена своего пароля)
patch /api/v1/users?id=42
authorization: bearer <token>
content-type: application/json

{
  "password": "new-plaintext-password"
}
```

```json
// ответ 200 (свой пароль — отдается новый токен)
{
  "id": 42,
  "username": "ivan",
  "email": "ivan@example.com",
  "privileges": 0,
  "password_version": 2,
  "token": "<новый jwt>"
}
```

```json
// запрос (админ меняет email и сбрасывает пароль юзеру → сессии юзера умирают)
patch /api/v1/users?id=42
authorization: bearer <admin-token>
content-type: application/json

{
  "email": "new-mail@example.com",
  "password": "temp-password-123"
}
```

```json
// ответ 200 (пароль менял не сам себе — токен не требуется)
{"id": 42, "username": "ivan", "email": "new-mail@example.com", "privileges": 0}
```

```json
// ответ 409 (email занят)
{"error": "email already taken"}
```

```json
// ответ 403 (права 0, id не свой)
{"error": "forbidden"}
```

### delete /users?id=x

- без параметров — `http 400`;
- не свой id при правах 0 — `http 403`;
- не найден — `http 404`;
- найден — удаление с каскадом, зафиксировано явно:
  1. удалить сообщения юзера (`messages.user_id`),
  2. удалить membership юзера (`chat_members.user_id`),
  3. по общему правилу чистки — удалить private-чаты, у которых осталось меньше двух участников,
  4. удалить чаты, где `owner_id` = удаляемый юзер: без этого шага группы, которыми он владел, остаются с висящим `owner_id` и fk не даст удалить запись (`http 500`). группы умирают вместе с владельцем (передача владения не делаем — тогда логика была бы в двух местах, каскад проще).

фронту для этого ничего специального не нужно.

сценарии:

```json
// запрос
delete /api/v1/users?id=42

// ответ 200
{"status": "deleted"}
```

```json
// ответ 403 (права 0, id не свой)
{"error": "forbidden"}
```

```json
// ответ 404
{"error": "user not found"}
```

---

## эндпоинты: чаты

### get /chats

**только свои чаты, для всех** (все записи `chat_members`, где `user_id` = id из токена). админка — про управление юзерами, а не про чтение чужих переписок; отдельного экрана «все чаты» на фронте нет.

в каждом элементе — `members` (короткая форма: id, username, privileges) и `last_message` (`message | null`): иначе фронт для имени собеседника в private и превью сделает `get /chats?id=x` на каждый диалог (n+1), а сортировать список диалогов по свежести будет нечем.

сортировка ответа: `last_message.id desc`, чаты без сообщений — в конце по `created_at desc`.

```json
// запрос
get /api/v1/chats

// ответ 200 (сперва чат со свежим сообщением)
[
  {
    "id": 9,
    "title": "рабочий чат",
    "created_at": "2025-01-02t09:00:00z",
    "type": "group",
    "owner_id": 1,
    "members": [
      {"id": 1, "username": "admin", "privileges": 1},
      {"id": 42, "username": "ivan", "privileges": 0}
    ],
    "last_message": {
      "id": 1024, "chat_id": 9, "user_id": 1,
      "sent_at": "2025-01-02t09:30:00z", "edited_at": null, "text": "всем привет"
    }
  },
  {
    "id": 7,
    "title": null,
    "created_at": "2025-01-01t12:05:00z",
    "type": "private",
    "owner_id": 42,
    "members": [
      {"id": 42, "username": "ivan", "privileges": 0},
      {"id": 43, "username": "masha", "privileges": 0}
    ],
    "last_message": null
  }
]
```

свой профиль в списке тоже присутствует — это норма (админке нужен полный список); фронт фильтрует себя сам.

### get /chats?id=x

чат + состав участников — иначе фронт не нарисует «кто в группе».

- нет параметра — `http 400`; чата нет — `http 404`; не участник — `http 403`.

```json
// запрос
get /api/v1/chats?id=7

// ответ 200
{
  "id": 7,
  "title": "маша",
  "created_at": "2025-01-01t12:05:00z",
  "type": "private",
  "owner_id": 42,
  "members": [
    {"id": 42, "username": "ivan", "privileges": 0},
    {"id": 43, "username": "masha", "privileges": 0}
  ]
}
```

```json
// ответ 403 (не участник)
{"error": "forbidden"}
```

### post /chats

создание чата. **участники задаются здесь же** — иначе группу не собрать.

логика:

- обязательные поля тела: `type`, `member_ids`; `title` обязателен для `group`, для `private` необязателен; не хватает — `http 400`;
- `member_ids` — айди участников **без** создателя: бэк добавляет создателя сам; дубликаты в `member_ids` и собственный id создателя игнорируются (иначе pk violation → `http 500`);
- `private` → в `member_ids` ровно один другой юзер; проверка «ровно 2 участника на чат» — в приложении внутри транзакции, без триггера;
- `group` → `member_ids` содержит минимум один id;
- несуществующий юзер в `member_ids` — `http 404`;
- **private идемпотентен**: если диалог с этой парой уже есть — вернуть существующий (`200`), фронт делает «клик на юзера → chat_id» без дубликатов (один диалог на пару).

сценарии:

```json
// запрос: личный диалог
post /api/v1/chats
authorization: bearer <token>
content-type: application/json

{
  "type": "private",
  "member_ids": [43]
}
```

```json
// ответ 201 (создан)
{
  "id": 7,
  "title": null,
  "created_at": "2025-01-01t12:05:00z",
  "type": "private",
  "owner_id": 42
}
```

```json
// ответ 200 (диалог уже существовал — idempotent)
{
  "id": 7,
  "title": null,
  "created_at": "2025-01-01t12:05:00z",
  "type": "private",
  "owner_id": 42
}
```

```json
// запрос: групповой чат
post /api/v1/chats
authorization: bearer <token>
content-type: application/json

{
  "title": "рабочий чат",
  "type": "group",
  "member_ids": [42, 43, 44]
}
```

```json
// ответ 201 (создатель id=1 добавлен автоматически, всего 4 участника)
{
  "id": 9,
  "title": "рабочий чат",
  "created_at": "2025-01-02t09:00:00z",
  "type": "group",
  "owner_id": 1
}
```

```json
// ответ 400 (group без member_ids)
{"error": "missing required field: member_ids"}
```

```json
// ответ 400 (private с двумя чужими id)
{"error": "private chat must have exactly one other member"}
```

```json
// ответ 404 (юзера из member_ids нет)
{"error": "user not found"}
```

### patch /chats?id=x

изменение `title`. только владелец (`owner_id`) или админ; иначе — `http 403`.

```json
// запрос
patch /api/v1/chats?id=9
authorization: bearer <owner-token>
content-type: application/json

{"title": "новое название"}
```

```json
// ответ 200
{"id": 9, "title": "новое название", "created_at": "2025-01-02t09:00:00z", "type": "group", "owner_id": 1}
```

### delete /chats?id=x

удаление чата, каскадно: участники и сообщения. только владелец или админ; иначе — `http 403`.

```json
// ответ 200
{"status": "deleted"}
```

### пост/удаление участников: /chats/members

управление участниками групповых чатов.

права (одна колонка `owner_id` в chats, без ролей в `chat_members`):

- **добавлять** (`post`) может любой участник чата; в private — `http 400` тем же текстом, что при создании («private chat must have exactly one other member»); юзер уже участник — `http 200` idempotent (иначе pk violation → `http 500`);
- **убирать себя** (`delete` с `user_id` = свой id) может любой участник;
- **убирать чужих** — только владелец чата или админ; иначе — `http 403`;
- **владелец выйти из своей группы не может** — `http 400` «удали чат» (иначе `owner_id` повиснет); после любого удаления участника — общее правило чистки (private с <2 участников удаляется целиком).

```json
// запрос: добавить участника
post /api/v1/chats/members
authorization: bearer <token>
content-type: application/json

{
  "chat_id": 9,
  "user_id": 45
}
```

```json
// ответ 200 (добавлен впервые или уже был — idempotent)
{"chat_id": 9, "user_id": 45}
```

```json
// ответ 400 (private-чат — участники им не управляются)
{"error": "private chat must have exactly one other member"}
```

```json
// запрос: выйти из чата / убрать чужого
delete /api/v1/chats/members?chat_id=9&user_id=45
```

```json
// ответ 200 (юзер вышел/убран; если это был private — чат удалился по общему правилу чистки)
{"status": "removed"}
```

```json
// ответ 400 (владелец пытается выйти из своей группы)
{"error": "owner cannot leave the chat; delete the chat instead"}
```

```json
// ответ 403 (убираешь чужого, не будучи владельцем)
{"error": "forbidden"}
```

```json
// ответ 404 (чата или юзера нет)
{"error": "chat not found"}
```

---

## эндпоинты: сообщения

### get /messages?chat_id=x

история сообщений чата. доступ — только участникам чата (`chat_members`), иначе `http 403`.

- `chat_id` — обязателен; чата нет — `http 404`, не участник — `http 403`;
- `limit` — сколько вернуть, по умолчанию 150 (последние);
- `before=<id>` — сообщения старее указанного id (догрузка истории при скролле вверх).

в каждом сообщении возвращаются `user_id` (отправитель — без него фронт не отличит своё от чужого) и `edited_at`.

```json
// запрос: последние 150 сообщений
get /api/v1/messages?chat_id=7

// ответ 200 (от старых к новым)
[
  {"id": 1023, "chat_id": 7, "user_id": 42, "sent_at": "2025-01-01t12:29:41z", "edited_at": null, "text": "ку"},
  {"id": 1024, "chat_id": 7, "user_id": 1, "sent_at": "2025-01-01t12:30:00z", "edited_at": null, "text": "привет!"}
]
```

```json
// запрос: догрузка истории
get /api/v1/messages?chat_id=7&limit=150&before=1023

// ответ 200
[
  {"id": 873, "chat_id": 7, "user_id": 1, "sent_at": "2025-01-01t11:00:00z", "edited_at": null, "text": "..."}
]
```

### post /messages

- обязательные поля тела: `chat_id`, `text`; не хватает или пустой text — `http 400`;
- `user_id` отправителя берется из токена, из тела не принимается;
- чата нет — `http 404`, не участник — `http 403`.

```json
// запрос
post /api/v1/messages
authorization: bearer <token>
content-type: application/json

{
  "chat_id": 7,
  "text": "привет!"
}
```

```json
// ответ 201
{
  "id": 1024,
  "chat_id": 7,
  "user_id": 1,
  "sent_at": "2025-01-01t12:30:00z",
  "edited_at": null,
  "text": "привет!"
}
```

### patch /messages?id=x

изменение текста сообщения.

- правило доступа: **`user_id` сообщения == мой id или `privileges` == 1**; иначе — `http 403` (без `user_id` в сообщении это проверить невозможно);
- при изменении — проставить `edited_at` = текущий timestamp.

```json
// запрос
patch /api/v1/messages?id=1024
authorization: bearer <token>
content-type: application/json

{"text": "привет! (исправлено)"}
```

```json
// ответ 200
{
  "id": 1024,
  "chat_id": 7,
  "user_id": 1,
  "sent_at": "2025-01-01t12:30:00z",
  "edited_at": "2025-01-01t12:35:10z",
  "text": "привет! (исправлено)"
}
```

```json
// ответ 403 (чужое сообщение, права 0)
{"error": "forbidden"}
```

### delete /messages?id=x

удаление сообщения. то же правило: автор или админ, иначе — `http 403`.

```json
// ответ 200
{"status": "deleted"}
```

---

## эндпоинт: health

### get /health

проверка живости сервиса. без авторизации, для compose/девопса.

```json
// ответ 200
{"status": "ok"}
```

---

## нюанс авторизации

при выпуске токена (`post /auth/login`) и при проверке `bearer`-токена на защищенных эндпоинтах обязательно сверять состояние пользователя с базой данных:

- пользователя нет — `http 401`;
- `password_version` в токене не совпадает с версией в бд (пароль менялся, старые сессии невалидны) — `http 401`.

---

## поведение фронтенда

- историю чата загружать по кусочкам: последние ~150 сообщений, догрузка более старых при скролле вверх через `before=<id>`;
- **поллинг определен однозначно**: полл = раз в 3–5 секунд `get /messages?chat_id=x&limit=150` + reconcile по `id`:
  - новый id → append;
  - пропал id → удалить из списка;
  - `text` отличается → обновить текст и показать маркер «изменено» (по `edited_at` — это один if);
  - reconcile применять только к `id` ≥ минимального id в ответе (все, что ниже, — неизменяемая история);
  - одним механизмом закрываются новые, отредактированные и удаленные сообщения;
- бабблы рисовать по сторонам, сравнивая `user_id` сообщения с id текущего пользователя из ответа `post /auth/login`;
- в private-чате название не рисовать (`title` = null) — показывать имя собеседника из `members` (оно приходит прямо в `get /chats` и в `get /chats?id=x`);
- список диалогов сортировать как отдает бэк: `last_message.id desc`, без сообщений — в конце по `created_at desc`; превью последнего сообщения — из `last_message`.
