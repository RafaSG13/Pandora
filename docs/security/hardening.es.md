# Uso seguro de Pandora

!!! note "Traducción"
    La página en inglés es la fuente de verdad de las páginas de seguridad; esta traducción puede ir por detrás de ella.

El [modelo de amenazas](threat-model.md) explica qué puede y qué no puede hacer Pandora. Esta página lo convierte en hábitos.

## Elige una contraseña maestra segura

Todo descansa en ella. Un atacante que copie `vault.json` puede adivinarla sin conexión, limitado solo por Argon2id (64 MiB, 3 pasadas) y por la fortaleza de la contraseña.

- Usa una frase de contraseña larga y única: varias palabras al azar, o al menos 16 caracteres. El mínimo que acepta Pandora es 10.
- No reutilices una contraseña de ningún otro servicio.
- Anótala en un lugar seguro y sin conexión. **No se puede recuperar**.

## Guarda una copia de seguridad que no dependa de la bóveda

`pandora export --values -o backup.age` escribe una copia de seguridad cifrada con age bajo una frase de contraseña distinta. Guárdala lejos del equipo. Es tu único camino de vuelta si se pierde la bóveda o se olvida la contraseña. Consulta [Copia de seguridad y recuperación](../guides/backup-and-recovery.md).

## Bloquea al irte

La interfaz se bloquea sola tras 5 minutos de inactividad (`lock_minutes`; `0` lo desactiva, algo no recomendado). Pulsa `L` para bloquear de inmediato. Al bloquear se elimina la clave de datos de la memoria, se vacían la lista y el formulario, y se borra un portapapeles pendiente.

## Cuidado con el portapapeles

- Las copias se borran a los 15 segundos (`clipboard_seconds`), o de inmediato con `x`, pero solo si el portapapeles sigue conteniendo lo que copió Pandora.
- Las copias se marcan para que el historial del portapapeles las omita donde el sistema tiene una convención para ello. Qué puede hacer cada entorno:

    | Entorno | ¿Ocultada? | Qué puede seguir registrando la copia |
    | ------- | ---------- | ------------------------------------- |
    | macOS | Sí (`org.nspasteboard.ConcealedType`) | Un gestor que ignore la marca |
    | Windows | Sí (formatos de exclusión de historial, monitor y nube) | Un gestor que ignore los formatos |
    | Wayland con `wl-copy` (`wl-clipboard`) | Sí (`wl-copy --sensitive`) | Un gestor que ignore la indicación |
    | Wayland sin `wl-copy` | No: copia simple | Gestores de portapapeles; instala `wl-clipboard` |
    | X11 | No: X11 no tiene marca | Cualquier cliente X y todos los gestores de portapapeles |
    | WSL | No: `clip.exe` no puede ocultar | El historial del portapapeles de Windows (`Win+V`) y el portapapeles en la nube |
    | Cualquier otro | No | Gestores de portapapeles |

    Cuando una copia no se oculta, `pandora get --copy` imprime una advertencia que explica el motivo y la interfaz lo indica en su aviso.
- El borrado sobrevive al cierre: lo hace un ayudante independiente, así que `q` justo después de `c`, y `pandora get --copy`, borran en el plazo previsto (siempre solo si el portapapeles no ha cambiado).
- **La marca de ocultación es una petición, no una protección.** Un gestor de portapapeles que la ignore registra el secreto, normalmente sin cifrar en disco y a veces sincronizado con la nube. Borrar el portapapeles **no** elimina esa copia: solo puede hacerlo el gestor. Copia un valor de prueba y comprueba si tu gestor lo muestra; si lo hace, excluye tu terminal en el gestor o deja de copiar (usa `pandora run`, o `get` hacia una tubería). Si un secreto ya quedó registrado, bórralo a mano del historial del gestor.
- **X11 no puede ocultar nada.** Cualquier programa conectado al mismo servidor X puede leer el portapapeles, registrar pulsaciones de teclas (incluida tu contraseña maestra) y hacer capturas de pantalla, sin privilegios especiales. Pandora avisa cuando copia en X11. Prefiere una sesión Wayland y mantén `clipboard_seconds` corto si tienes que copiar. `run` y `get` evitan el portapapeles, pero tampoco están a salvo de malware que se ejecute como tu usuario: puede leer el entorno de un proceso hijo de `run`.

## Prefiere `run` a los archivos, y el prompt al entorno

| En lugar de | Prefiere | Por qué |
| ----------- | -------- | ------- |
| Un archivo `.env` con valores reales | `pandora run -s NAME=VAR -- cmd` | La variable existe solo para ese proceso y sus hijos. |
| `PANDORA_MASTER_PASSWORD` en el perfil de tu shell | El prompt oculto | Las variables de entorno pueden ser visibles para otros procesos de tu usuario. |
| `PANDORA_PASSPHRASE` | El prompt, cuando sea interactivo | Mismo motivo. |
| `pandora get x` en un shell donde se guarda el historial | `pandora run`, o `$(pandora get -n x)` en un script | Mantiene el valor fuera del historial de desplazamiento de tu terminal. |

Si debes usar `pandora env > .env`, borra el archivo cuando termines. `pandora env` se niega a imprimir valores en un terminal salvo que pases `--force`.

## No pongas secretos en nombres ni en notas

Los títulos, las categorías, las notas y las etiquetas están cifrados en la bóveda, pero se muestran en claro en pantalla y `pandora export` sin `--values` los escribe en claro. Un secreto en el campo de notas es un secreto en texto plano en esa exportación.

## Trata los archivos importados como secretos

Las exportaciones `dotenv` y Bitwarden JSON contienen tus valores en texto plano. Ejecuta primero `pandora import --dry-run` y borra el archivo de origen una vez que hayas comprobado el resultado.

## Mantén Pandora al día y verifica lo que instalas

Descarga las versiones solo desde la [página de Releases](https://github.com/RafaSG13/Pandora/releases) oficial, y comprueba el archivo con `gh attestation verify <archive> --repo RafaSG13/Pandora` además de con `checksums.txt` (consulta [Instalación](../getting-started/installation.md)). Los binarios aún no están firmados por Apple ni por Microsoft, ni notarizados.

## Equipos compartidos

Pandora protege contra la exposición casual, no contra otros usuarios con root ni contra malware que se ejecute como tú. No guardes una bóveda en un equipo que no controlas.
