# Guía de la línea de comandos

`pandora` sin argumentos abre la interfaz. Con un comando se ejecuta de forma no interactiva, lo que resulta útil para scripts y CI. Los datos van a stdout; los mensajes y errores, a stderr. Códigos de salida: `0` éxito, `1` error en tiempo de ejecución (incluida una confirmación rechazada), `2` error de uso, `3` solo desde `pandora expiring` (algo ha caducado o está por caducar). `pandora help` y `pandora <command> -h` muestran los flags. Las páginas de manual vienen con los archivos de las versiones y con Homebrew (`man pandora`, `man pandora-get`); `pandora man [COMMAND]` imprime una en formato roff, por ejemplo `pandora man get | man -l -` (`mandoc -a` en macOS). Los flags pueden ir antes o después de los argumentos. El flag global `--vault FILE|PROFILE` va antes del comando y elige la bóveda para esa ejecución: un nombre de perfil de `profiles` en `config.json`, o un archivo de bóveda (una ruta con separador, o que empiece por `.` o `~`). Tiene prioridad sobre `PANDORA_VAULT` y `vault_path`; por sí solo abre la interfaz con esa bóveda.

| Comando | Qué hace |
| ------- | -------- |
| `pandora list [--category C] [--tag T] [--json]` | Títulos, categorías, fechas de creación y caducidad, y etiquetas. Nunca muestra valores. `--tag` (`-t`) conserva los secretos que tienen la etiqueta; repítelo o sepáralas con comas para exigir varias. `--json` incluye siempre todas las claves: `username` es `""` y `tags` es `[]` cuando no hay ninguno. |
| `pandora expiring [--within 14d] [--json]` | Lista los secretos que han caducado o caducan dentro del plazo, el más próximo primero (nunca valores). El plazo es `--within` (días, `14` o `14d`) o, si no, `expiry_warn_days` del archivo de configuración (por defecto 14). Sale con `3` cuando la lista no está vacía y con `0` cuando no vence nada, para que cron y CI puedan actuar. `--json` imprime un array de `{title, category, expires, days, status}`: `days` es negativo una vez caducado y `status` es `expired` o `expiring` (hoy cuenta como por caducar); un resultado vacío es `[]`. |
| `pandora get <title> [-n] [--copy]` | Imprime el valor seguido de un salto de línea, de modo que `add` y luego `get` reproducen el archivo que enviaste por la tubería. `-n` o `--no-newline` omite el salto de línea (para `$(...)` y tuberías). `--copy` pone el valor en el portapapeles en lugar de imprimirlo, ocultado igual que la copia de la TUI; un proceso auxiliar independiente lo borra tras `clipboard_seconds` si aún contiene el valor, aunque el comando ya haya terminado. Sale con `1` si el secreto no existe. |
| `pandora history <title> [--json]` | Lista los valores anteriores de un secreto, el más reciente primero: `-1` es el último, con la fecha en que dejó de ser el actual. Nunca imprime valores. `--json` imprime `[{version, replaced}]`; un secreto sin historial da `[]`. |
| `pandora get <title> --version -1` | `get` también lee un valor anterior: `0` es el actual (por defecto), `-1` el anterior, `-2` el anterior a ese. Sale con `1` si no existe esa versión. |
| `pandora restore <title> [--version -1]` | Vuelve a hacer actual un valor anterior. El valor al que sustituye pasa a ser `-1`, de modo que una restauración se puede deshacer con otra `restore`. |
| `pandora log [--since 7d\|12h\|YYYY-MM-DD] [--json]` | Imprime el registro de auditoría, el más antiguo primero: hora (local), acción y título del secreto, nunca valores. Necesita la contraseña maestra. `--json` imprime `[{time, action, title}]` con `time` en RFC 3339 UTC; una `export` solo de metadatos tiene el título vacío. Si `audit_log` está desactivado y nunca se registró nada, lo indica en stderr. Las líneas que no se pueden leer se cuentan en una advertencia. |
| `pandora profile list [--json]` | Lista los perfiles de bóveda de `config.json`: nombre, archivo de bóveda y `*` para el que está en uso. `--json` imprime `[{name, path, active}]`. Nunca desbloquea la bóveda. |
| `pandora add <title> [-c CATEGORY] [-u USERNAME] [--tag TAG] [--notes TEXT] [--expires YYYY-MM-DD]` | Guarda un secreto nuevo. El valor se lee de stdin cuando hay una tubería (cualquier número de líneas, se quita un salto de línea final; `pandora add key < id_ed25519`) o se escribe en un prompt oculto en una terminal (una línea). `--username` (`-u`) registra un usuario o correo electrónico. `--tag` (`-t`) puede repetirse o separarse con comas. Se rechazan los valores vacíos, los de más de 32 KB, los títulos duplicados, las fechas no válidas y las etiquetas no válidas. |
| `pandora edit TITLE [--title NEW] [-c CAT] [-u USER] [-t TAG ...] [--notes TEXT] [--expires DATE] [--value-stdin]` | Cambia solo los campos cuyos flags se indican (`""` vacía uno; `--tag` sustituye todo el conjunto de etiquetas); se conservan el historial, la fecha de creación y el registro. `--value-stdin` también sustituye el valor (stdin, o un prompt oculto en una terminal). No se escribe nada cuando nada cambia. Sin ningún flag abre el valor y luego las notas en `$VISUAL` o `$EDITOR` (se admiten argumentos, separados por espacios), a través de un archivo `0600` en un directorio privado que después se sobrescribe y se elimina. Los editores pueden guardar archivos de intercambio, copia o deshacer con el secreto, y Pandora solo avisa de ello. Las notas deben ocupar una sola línea. |
| `pandora tag add\|rm TITLE TAG...` | Añade o quita etiquetas sin tocar ningún otro campo. Imprime `No change` cuando nada cambia. |
| `pandora rm <title> [-y]` | Elimina un secreto. Pregunta en una terminal; sin terminal se niega, salvo que se indique `-y`. |
| `pandora run [-s TITLE[=ENV_NAME] ...] [--env-file FILE ...] -- cmd args...` | Ejecuta `cmd` con cada secreto en una variable de entorno que existe solo para ese proceso. `ENV_NAME` es por defecto el título en mayúsculas con los demás caracteres sustituidos por `_`. Falla antes de ejecutar nada si falta un secreto; sale con el código de salida del comando. `--env-file FILE` (repetible) lee líneas `NAME=value` con sintaxis dotenv y sustituye cada referencia `pandora://TITLE` de un valor por el secreto (los demás valores pasan tal cual; se ignoran los valores vacíos); un nombre definido por `-s` y por un archivo, o por dos archivos, es un error de uso. |
| `pandora env -s TITLE[=ENV_NAME] [-s ...] [--force]` | Imprime una línea `KEY=value` por secreto, en formato dotenv (`pandora env -s github-token > .env`). Los nombres por defecto son como en `run`. Los valores formados solo por letras, dígitos y `_./:@%+-` van sin comillas; cualquier otro va entre comillas dobles con `\\`, `\"`, `\n`, `\r` y `\$` escapados, de modo que los valores de varias líneas ocupan una sola. Como imprime valores, se niega (sale con `2`) cuando stdout es una terminal, salvo que pases `--force`. Falla antes de imprimir nada si falta un secreto. |
| `pandora inject [-i TEMPLATE] [-o FILE] [--force]` | Copia una plantilla (stdin por defecto) sustituyendo cada referencia `pandora://TITLE` por el valor del secreto, incluidos los valores de varias líneas. Un título termina en un espacio en blanco, unas comillas, un paréntesis o uno de ``$,;\|&``; escribe los demás caracteres codificados con porcentaje (`pandora://My%20Key`). Los valores se insertan una sola vez y nunca se vuelven a analizar. Con `-o FILE` el archivo se crea con modo `0600` y se rechaza un archivo existente salvo con `--force`; en stdout se niega (sale con `2`) si es una terminal, salvo con `--force`. Un título desconocido falla antes de escribir nada. Registro de auditoría: una entrada `inject` por cada secreto distinto. |
| `pandora export [--values] [-o FILE] [--force]` | Escribe los metadatos como JSON. Con `--values` se incluyen los valores y todo el archivo se cifra. |
| `pandora import FILE [--format FORMAT] [--values] [--overwrite] [--dry-run] [-c|--category C]` | Lee un archivo (`-` para stdin). `--format` es `pandora` (por defecto, la exportación propia de Pandora) o uno de los formatos de [Importar desde otras herramientas](../guides/importing.md). Los títulos existentes se omiten salvo con `--overwrite`; con el formato Pandora los valores se restauran solo con `--values`. Todo el archivo se valida antes de escribir nada. `--dry-run` lista lo que se importaría, sustituiría y omitiría, y no escribe nada. |
| `pandora doctor [--fix] [-y]` | Comprueba `vault.json` y `vault.json.bak` con tu contraseña maestra y termina con `OK: the vault opens and holds N secrets.` cuando la bóveda está bien. `--fix` restaura desde la copia de seguridad un `vault.json` dañado o ausente, valores incluidos (pregunta salvo con `-y`; el archivo dañado se conserva como `vault.json.corrupt`). Sale con `1` mientras queden problemas. |
| `pandora merge [--base FILE] [--into FILE] [OTHER...]` | Fusiona archivos de bóveda en la bóveda: sin `OTHER`, las copias en conflicto que dejó una herramienta de sincronización a su lado, que después se eliminan. Se conservan los cambios de ambos lados; cuando ambos cambiaron un mismo secreto, gana el cambio más reciente y el otro valor pasa a su historial. `--base` indica el ancestro común (por defecto: la última bóveda sincronizada). `--into FILE` fusiona en otro archivo de bóveda (un controlador de fusión de git: `pandora merge --base %O --into %A %B`). Sale con `1` y no escribe nada cuando los archivos usan claves de datos distintas o la contraseña maestra cambió en ambos lados. Consulta [Sincronizar entre equipos](../guides/sync.md). |
| `pandora id` | Imprime la clave para compartir de esta bóveda (stdout) y su huella (stderr). |
| `pandora peer add NAME KEY\|KEYFILE [-y]` / `peer list [--json]` / `peer rm NAME [-y]` | Gestiona las bóvedas de confianza con las que intercambiar secretos. `add` muestra la huella de la clave y te pide confirmar que coincide con `pandora id` en el otro equipo. |
| `pandora export --values --to PEER [-s TITLE ...]` | Cifra (y firma) solo esos secretos para un par de confianza; `pandora import FILE --values` en el otro equipo lo abre sin frase de contraseña y rechaza los archivos sin firma, alterados o ajenos. |
| `pandora passwd [--rotate-key]` | Cambia la contraseña maestra (necesita una terminal). Los valores siguen siendo válidos. `--rotate-key` también sustituye la clave de datos y vuelve a cifrar cada valor, de modo que una copia antigua de `vault.json` con la contraseña antigua no abre nada actual; úsalo tras una sospecha de filtración. También sustituye tu identidad para compartir: los pares deben quitar esta bóveda y añadirla de nuevo (se imprime la nueva huella). |
| `pandora version` | Imprime la versión, el commit y la fecha de compilación (también `pandora --version`). |
| `pandora gen [--length 8-128] [--charset alnum\|symbols\|hex] [--count 1-100]` | Imprime secretos aleatorios (por defecto: uno de 24 letras y dígitos) con `crypto/rand`. No guarda nada. |
| `pandora config path` / `config get [KEY]` | Imprime dónde está `config.json` (el archivo no tiene por qué existir), o los ajustes efectivos tras combinar entorno, archivo y valores por defecto (un `key = value` por línea, o solo el valor de una clave). Solo lectura: edita el archivo a mano. |
| `pandora completion bash\|zsh\|fish\|powershell` | Imprime un script de autocompletado de shell (ver más abajo). |

## Ejemplos

```sh
printf '%s' "$TOKEN" | pandora add github-token -c Tokens --expires 2027-01-31
pandora list --category tokens --json
pandora list --tag prod --tag db            # secrets with both tags
pandora run -s github-token=GITHUB_TOKEN -- gh api user
pandora env -s github-token=GITHUB_TOKEN > .env   # dotenv file; delete it when done
pandora inject -i config.tmpl -o config.yml        # config.tmpl holds pandora://TITLE references
pandora export -o names.json                # metadata only, plain JSON
pandora export --values -o backup.age       # prompts twice for a passphrase
PANDORA_PASSPHRASE=... pandora import backup.age --values --overwrite
```


## Autocompletado de shell {#shell-completion}

El autocompletado ofrece comandos, flags, títulos de secretos (`get`, `rm`, `run -s`), categorías (`-c`) y nombres de archivo. Los nombres están cifrados, así que los títulos y las categorías se ofrecen solo cuando `PANDORA_MASTER_PASSWORD` está exportada en tu shell; de lo contrario el autocompletado no dice nada sobre ellos y nunca pide nada. Los valores nunca se leen.

```sh
# bash    (add to ~/.bashrc)
source <(pandora completion bash)
# zsh     (add to ~/.zshrc, after compinit)
source <(pandora completion zsh)
# fish
pandora completion fish > ~/.config/fish/completions/pandora.fish
# PowerShell
pandora completion powershell | Out-String | Invoke-Expression
```

Para ver los flags de cada comando tal como los imprime el programa, consulta [Flags de los comandos](cli-flags.md).
