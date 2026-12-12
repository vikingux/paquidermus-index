package indice

// FormatoDB sube cuando cambia el esquema SQL (obliga a reconstruir).
const FormatoDB = "1"

const ddl = `
PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
PRAGMA busy_timeout=5000;
CREATE TABLE IF NOT EXISTS meta(k TEXT PRIMARY KEY, v TEXT);
CREATE TABLE IF NOT EXISTS archivo(ruta TEXT PRIMARY KEY, doc_id TEXT, titulo TEXT, tamano INT, mtime INT, sha256 TEXT, perfil TEXT, bloques INT, diags TEXT, ambito TEXT);
CREATE TABLE IF NOT EXISTS bloque(n INTEGER PRIMARY KEY, ruta TEXT NOT NULL, ord INT NOT NULL, id TEXT, tipo_crudo TEXT, tipo TEXT, familia TEXT, titulo TEXT, props TEXT, cuerpo TEXT, texto TEXT, linea INT, linea_fin INT, hash TEXT, ancla TEXT, oculto INT NOT NULL DEFAULT 0, UNIQUE(ruta, ord));
CREATE INDEX IF NOT EXISTS bloque_id ON bloque(id);
CREATE INDEX IF NOT EXISTS bloque_tipo ON bloque(tipo);
CREATE TABLE IF NOT EXISTS faceta(n INT, clave TEXT, valor TEXT);
CREATE INDEX IF NOT EXISTS faceta_cv ON faceta(clave, valor);
CREATE INDEX IF NOT EXISTS faceta_n ON faceta(n);
CREATE TABLE IF NOT EXISTS rel(n INT, campo TEXT, tipo TEXT, destino TEXT);
CREATE INDEX IF NOT EXISTS rel_dest ON rel(destino);
CREATE INDEX IF NOT EXISTS rel_n ON rel(n);
CREATE TABLE IF NOT EXISTS diag(n INT, codigo TEXT, campo TEXT, mensaje TEXT);
CREATE INDEX IF NOT EXISTS diag_n ON diag(n);
CREATE TABLE IF NOT EXISTS autor(n INTEGER PRIMARY KEY, commit_ TEXT, nombre TEXT, email TEXT, ts INT, sin_commit INT);
CREATE VIRTUAL TABLE IF NOT EXISTS bloque_fts USING fts5(id, tipo, titulo, texto, tokenize='unicode61 remove_diacritics 2');
CREATE TABLE IF NOT EXISTS evento(n INTEGER PRIMARY KEY, ruta TEXT, id TEXT, cambio TEXT, ts INT);
CREATE TABLE IF NOT EXISTS defensa(ruta TEXT NOT NULL, linea INT, id TEXT, accion TEXT, tipos TEXT);
CREATE INDEX IF NOT EXISTS defensa_ruta ON defensa(ruta);
`
