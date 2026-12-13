# Importing from other tools

`pandora import --format FORMAT FILE` reads files from other tools. Add `--dry-run` first to see what would be imported, replaced or skipped; nothing is written. Existing titles are skipped unless you pass `--overwrite`. These files hold your secrets in plain text: delete them once you have checked the import.

```sh
pandora import --format dotenv .env --category ci --dry-run
pandora import --format bitwarden-json bitwarden_export.json
pandora import --format 1password-csv 1password_export.csv --dry-run
pandora import --format 1password-1pux 1password_export.1pux --dry-run
pandora import --format chrome-csv "Chrome Passwords.csv" --dry-run
pandora import --format keepass-xml keepass_export.xml --dry-run
```

| Format | How it maps |
| ------ | ----------- |
| `dotenv` | The inverse of `pandora env`. Title = variable name, value = its value. Accepts blank lines, `#` comments, an optional `export ` prefix, bare values (a trailing ` # comment` is dropped), `'literal'` values and `"double-quoted"` values with `\\ \" \n \r \t \$` escapes, which may span lines. `--category` gives every secret a category. A syntax error or a repeated variable aborts the whole import and names the line; an empty value is skipped. |
| `bitwarden-json` | An **unencrypted** Bitwarden export (Settings, Export vault, `.json`; encrypted exports are rejected). A login becomes a secret whose value is its password; its user name becomes the secret's username, and its notes and first URL are kept in the (single-line) notes. A secure note becomes a secret whose value is the note. The folder becomes the category and the original dates are kept. Items with the same name get ` (2)`, ` (3)`. Cards, identities, logins without a password, **TOTP seeds** and custom fields are not imported; each skipped item is listed with its reason on stderr. |
| `1password-csv` | A 1Password 8 CSV export (`Title,Url,Username,Password,OTPAuth,Favorite,Archived,Tags,Notes`; the header may be in any case and columns in any order, but `Title` and `Password` are required). Title = the item title, value = its password (it may span lines); the user name becomes the username, and notes and URL are kept in the notes. `Tags` (split on `,` or `;`) become tags and `Archived` adds the tag `archived`. No category and no dates (created = today). Items with the same title get ` (2)`, ` (3)`. Rows without a password and **TOTP seeds** are not imported; unknown columns are reported. |
| `1password-1pux` | A 1Password **1PUX** export (File, Export, `.1pux`), read in memory without unpacking it. A Login becomes a secret whose value is its password, with the user name as username and notes and URL kept in the notes; a Password item uses its password; a Secure Note becomes a secret whose value is the note. The vault name becomes the category, tags are kept, archived items add the tag `archived`, and the original dates are kept. Items with the same title get ` (2)`, ` (3)`. Cards, identities and other categories, logins without a password, **TOTP seeds**, custom fields, attachments and old passwords are not imported; each is listed on stderr. |
| `chrome-csv` | A Chrome (or Edge) password CSV export (`name,url,username,password,note`; the header may be in any case and columns in any order, but `name`, `url`, `username` and `password` are required). Title = `name`, or the host of the URL when the name is empty; value = the password (it may span lines); the user name becomes the username, and the note and URL are kept in the notes. No category, tags or dates (created = today). Several accounts of one site get ` (2)`, ` (3)`. Rows without a password are not imported; unknown columns are reported. |
| `keepass-xml` | A KeePass 2 XML export (File > Export > KeePass XML (2.x)) or a KeePassXC XML export (Database > Export > XML). Exports with protected (encrypted) values are rejected. Title = the entry title, value = its password; the user name becomes the username, and notes and URL are kept in the notes. The group path (without the top group) becomes the category, `Tags` become tags, and creation, modification and expiry dates are kept (expiry only if the entry expires). Entries in the Recycle Bin are not imported. **TOTP seeds**, custom fields, attachments and old versions are not imported and are listed on stderr. Entries without a password are skipped; items with the same name get ` (2)`, ` (3)`. |

Tags from other tools are normalized (lower case, spaces become `-`; invalid ones and those over the limit of 10 are dropped with a note). Archived items carry the tag `archived`. What is not imported (TOTP seeds, custom fields, attachments, old versions) is listed as `Note: … not imported: …`.

The mapping follows Bitwarden's documented export layout and was tested with synthetic files only; if a real export imports oddly, `--dry-run` shows the plan before anything changes.
