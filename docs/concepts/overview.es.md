# Cómo funciona Pandora

## Qué se guarda y dónde

```mermaid
flowchart TD
    PW["Master password"] -->|"Argon2id (64 MiB, 3 passes)"| WK["Wrapping key"]
    WK -->|unwraps| DK["Random data key"]
    DK -->|"XChaCha20-Poly1305, one sealed record per secret"| VAULT[("vault.json<br/>values, names, categories, notes, dates")]
    VAULT -. "copy before every write" .-> BAK[("vault.json.bak")]
```

| Datos | Dónde |
| ---- | ----- |
| **Valores** de los secretos y valores anteriores | `vault.json` en el directorio de configuración del usuario, dentro del registro de cada secreto, cifrados con la clave de datos. Los valores son texto de hasta 32 KB. |
| **Nombres**, categorías, nombres de usuario, notas, etiquetas, fechas | Los mismos registros de `vault.json`. La versión anterior del archivo se conserva como `vault.json.bak`, también cifrada y completa. |
| **Identidad para compartir** y pares de confianza | Dentro de `vault.json`, cifrados (consulta [Compartir](../security/sharing.md)). |
| **Registro de auditoría** (opcional) | `audit.log`, una línea cifrada por acción (consulta [Historial y registro de auditoría](../guides/history-and-audit.md)). |
| **Ajustes** | `config.json`, junto a la bóveda. Texto plano, nunca contiene secretos. |

El directorio de configuración del usuario es `~/Library/Application Support` en macOS, `$XDG_CONFIG_HOME` o `~/.config` en Linux y `%AppData%` en Windows.

No se guarda nada en ningún otro lugar del sistema. El archivo de la bóveda es JSON con formato legible y un registro cifrado por línea; sin la contraseña maestra solo muestra el número de secretos y el tamaño de cada registro, redondeado hacia arriba a 256 bytes. Un manifiesto cifrado enumera todos los registros, de modo que un registro eliminado, añadido, intercambiado o sustituido por una copia anterior hace que la bóveda no se abra, en lugar de cambiar sin avisar.

## Dos claves, una contraseña

Pandora nunca cifra tus datos directamente con la contraseña maestra.

1. Se genera una vez una **clave de datos** aleatoria de 32 bytes, al crear la bóveda.
2. La contraseña maestra se alarga con **Argon2id** hasta obtener una **clave de envoltura**, que cifra la clave de datos. La clave de datos cifrada se guarda en `vault.json` como `wrapped_key`.
3. La clave de datos cifra los metadatos, cada valor, la identidad para compartir y el registro de auditoría.

Cambiar la contraseña maestra (`pandora passwd`) solo vuelve a envolver la clave de datos, así que no hace falta reescribir ningún registro (`--rotate-key` también sustituye la clave y vuelve a cifrar todos los registros). El inconveniente se describe en las [limitaciones conocidas](../security/threat-model.md#known-limitations).

## La sesión

`Unlock` deriva la clave de envoltura, abre la clave de datos y la mantiene en memoria en una sesión a nivel de paquete. Sin ella, toda operación del paquete `store` devuelve `ErrLocked`. `Lock` la pone a cero. La interfaz descarta la sesión tras un tiempo de inactividad (5 minutos por defecto, `lock_minutes`) o cuando pulsas `L`. El borrado de la memoria es de mejor esfuerzo: Go no garantiza que se borren las copias.

## Capas

```mermaid
flowchart TD
    main["cmd/pandora"] -->|no arguments| tui["internal/tui<br/>terminal interface"]
    main -->|subcommand| cli["internal/cli<br/>scripts and CI"]
    tui --> store["internal/store<br/>vault, sharing"]
    cli --> store
    tui --> config["internal/config"]
    cli --> config
    store --> VF[("vault.json")]
```

La interfaz y la línea de comandos hablan solo con la capa de almacenamiento, y siempre por **título**. La capa de almacenamiento asocia internamente cada título con su ID de registro aleatorio. Los archivos de exportación e importación y quienes llaman nunca ven los IDs. Las [notas de arquitectura](../ARCHITECTURE.md) recorren paquete por paquete.

## Orden de escritura

Cada escritura se ordena para que un fallo no pueda hacer perder datos:

- Cada escritura carga y descifra primero la bóveda y se aborta si hay un error, de modo que una bóveda corrupta o manipulada nunca se sobrescribe.
- Solo se vuelven a cifrar los registros que cambiaron, además del manifiesto.
- Las escrituras de la bóveda pasan por un archivo temporal en el mismo directorio y un renombrado atómico, tras copiar el contenido anterior a `vault.json.bak`.
- Quienes escriben mantienen un bloqueo exclusivo de archivo del sistema (`vault.lock`), así que dos procesos de Pandora se ejecutan en serie en lugar de sobrescribirse mutuamente.
