// Package indice mantiene el índice SQLite derivado de los .lnd de un workspace.
// El .lnd es la verdad: el índice se puede borrar y regenerar (paquidermus scan --fresh).
package indice

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"paquidermus/internal/atomicfs"
	"paquidermus/internal/zipread"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"paquidermus/esquema"
	"paquidermus/internal/lnd"
)

// Dir es la carpeta del índice dentro del workspace.
const Dir = ".paquidermus"

// Version del programa.
var Version = "v0.5.1"

// Workspace abierto.
type Workspace struct {
	// dbRuta, lect: read-only connections for parallel ranking (paralelo.go).
	dbRuta  string
	lect    *lectores
	Raiz    string
	DB      *sql.DB
	Esq     *esquema.Esquema
	Packs   []EstadoPack // packs de .paquidermus/packs/ (vacío si no hay)
	Ignorar []string
	Ext     []string
	Ahora   func() time.Time
	Emb     ConfigEmb
	Rerank  ConfigRerank
	// AvisosConfig: avisos de config.lnd (claves fuera de @config, desconocidas, valores inválidos).
	AvisosConfig []string
	// Progreso: si no es nil, embed escribe avance aquí (la CLI usa stderr).
	Progreso io.Writer
	// MCPToken: «sha256:HEX» or «secret://env/VAR» (never the plain token).
	MCPToken string
	// MCPTokenRead: optional read-only token hash (same formats as MCPToken).
	MCPTokenRead string
	// MCPAuthRead / MCPAuthWrite: "none" or "token" (defaults: read none, write token).
	MCPAuthRead, MCPAuthWrite string
	// GitBlame: after each scan, store each block's last commit and author (autor.go).
	// GitBlameEmail also stores author e-mails (off by default: they identify people).
	GitBlame, GitBlameEmail bool
	// Defensa: Memory Defense (defensa.go); off by default.
	Defensa ConfigDefensa
	// IntegrityPub: pinned base64 Ed25519 key for «integrity verify»; IntegrityKey: «secret://env/VAR» signing key.
	IntegrityPub, IntegrityKey string
	// Zip: index the .lnd files inside .zip archives (zip.go; off by default; enable with `zip: yes`), under ZipLim.
	Zip    bool
	ZipLim zipread.Limits

	usage *UsageLog
}

// Buscar sube desde dir hasta encontrar .paquidermus/.
func Buscar(dir string) (string, error) {
	d, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if st, err := os.Stat(filepath.Join(d, Dir)); err == nil && st.IsDir() {
			return d, nil
		}
		p := filepath.Dir(d)
		if p == d {
			return "", errors.New("no workspace found: run «paquidermus init» in the root folder")
		}
		d = p
	}
}

// IgnorarDefecto: rutas que nunca se indexan.
var IgnorarDefecto = []string{".git", "node_modules", Dir, "vendor", "INDEX.lnd", "INDICE.lnd"}

const configDefecto = `# Paquidermus configuration
Local index settings. The index (index.db) is derived: it can be deleted. Every key goes INSIDE the @config block, before its closing «@@»; keys outside it are ignored (with a warning).

// perfil: lnd-1.1 · ámbito: paquidermus/config

@config paquidermus
extension: .lnd
ignore: .git
ignore: node_modules
ignore: INDEX.lnd
// Embeddings (paquidermus-vec). Default: local Ollama. Uncomment to change.
// embeddings: yes
// embeddings_url: http://localhost:11434
// embeddings_model: nomic-embed-text
// Remote OpenAI-compatible server (e.g. self-hosted SIE):
// embeddings_url: https://YOUR-SIE-HOST/v1
// embeddings_model: BAAI/bge-m3
// embeddings_api_key: secret://env/SIE_API_KEY
// embeddings_basic_auth: secret://env/SIE_BASIC_AUTH
// embeddings_api_key_header: x-api-key
// embeddings_batch: 8
// embeddings_timeout: 300s
// embeddings_max_chars: 2000
// Per-endpoint limits (shared by every namespace using the URL):
// embeddings_concurrency: 1
// embeddings_rate: 2
// Emergency fallback serving the SAME model (off | auto | always):
// embeddings_fallback: auto
// embeddings_fallback_url: https://BACKUP-HOST/v1
// embeddings_fallback_api_key: secret://env/EMBEDDINGS_FALLBACK_KEY
// embeddings_fallback_after: 3
// embeddings_fallback_cooldown: 5m
// Optional local multilingual tier (MIT open weights, served by Text Embeddings Inference):
// embeddings_url: http://localhost:8082/v1
// embeddings_model: hindsight-ai/hs-embed-1
// Memory Defense (opt-in, off by default): redact or block secrets and PII before indexing.
// memory_defense: redact
// memory_defense_kinds: all
// rerank: yes
// rerank_url: http://localhost:8081
// rerank_model: hindsight-ai/hs-rerank-1
// rerank_top: 30
@@

Secrets are only read from env vars (secret://env/VAR), never written here. Basic auth env value is user:password; key and basic together need embeddings_api_key_header x-api-key. Changing the model or prefixes requires «embed --regenerate».
`

// Init crea .paquidermus/ con config.lnd e index.db.
func Init(dir string) (*Workspace, error) {
	raiz, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(raiz, Dir), 0o755); err != nil {
		return nil, err
	}
	cfg := filepath.Join(raiz, Dir, "config.lnd")
	if _, err := os.Stat(cfg); os.IsNotExist(err) {
		if err := atomicfs.WriteFile(cfg, []byte(configDefecto), 0o644); err != nil {
			return nil, err
		}
	}
	gi := filepath.Join(raiz, Dir, ".gitignore")
	if _, err := os.Stat(gi); os.IsNotExist(err) {
		atomicfs.WriteFile(gi, []byte("index.db*\n"), 0o644)
	}
	// packs ya presentes y sin pack.lock: init los fija (confianza en el primer uso, 1.4 §6.3)
	if _, err := os.Stat(filepath.Join(raiz, Dir, PacksDir, LockPack)); os.IsNotExist(err) {
		if _, _, err := EscribirLock(raiz); err != nil {
			return nil, err
		}
	}
	return Abrir(raiz)
}

// dsnArchivo is the file DSN for both drivers (ncruces and mattn).
// _txlock=immediate makes every default write transaction BEGIN IMMEDIATE,
// so a scan that reads and then writes cannot hit SQLITE_BUSY_SNAPSHOT
// when another connection commits in between (case C1). Implicit read
// queries and read-only transactions stay deferred.
func dsnArchivo(ruta string) string {
	return "file:" + ruta + "?_txlock=immediate"
}

// Abrir abre el workspace en raiz (que debe tener .paquidermus/).
func Abrir(raiz string) (*Workspace, error) {
	return abrirEn(raiz, filepath.Join(raiz, Dir, "index.db"))
}

func abrirEn(raiz, dbpath string) (*Workspace, error) {
	db, err := abrirDB(dbpath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(ddl); err != nil {
		db.Close()
		return nil, fmt.Errorf("creando tablas: %w", err)
	}
	// Índices anteriores a la columna «ancla»: se añade vacía. Sus bloques quedan con el hash
	// de ancla viejo (sha256 de Texto()) y toda ancla contra ellos sale «stale» hasta
	// «scan --fresh»; no se reescribe nada al leer.
	if !tieneColumna(db, "archivo", "ambito") { // lane 0: vacía hasta reindexar; se lee del disco
		if _, err := db.Exec("ALTER TABLE archivo ADD COLUMN ambito TEXT"); err != nil {
			db.Close()
			return nil, fmt.Errorf("migrando archivo.ambito: %w", err)
		}
	}
	if !tieneColumna(db, "bloque", "ancla") {
		if _, err := db.Exec("ALTER TABLE bloque ADD COLUMN ancla TEXT"); err != nil {
			db.Close()
			return nil, fmt.Errorf("migrando bloque.ancla: %w", err)
		}
	}
	// Previous indexes lack «oculto»: add it and backfill from props so hidden
	// blocks are not visible until the next scan.
	if !tieneColumna(db, "bloque", "oculto") {
		if _, err := db.Exec("ALTER TABLE bloque ADD COLUMN oculto INT NOT NULL DEFAULT 0"); err != nil {
			db.Close()
			return nil, fmt.Errorf("migrating bloque.oculto: %w", err)
		}
		if err := backfillOculto(db); err != nil {
			db.Close()
			return nil, fmt.Errorf("backfilling bloque.oculto: %w", err)
		}
	}
	esq, packs, err := CargarEsquema(raiz)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("leyendo packs: %w", err)
	}
	w := &Workspace{Raiz: raiz, DB: db, dbRuta: dbpath, lect: &lectores{}, Esq: esq, Packs: packs, Ignorar: append([]string{}, IgnorarDefecto...), Ext: []string{".lnd"}, Zip: false, Ahora: time.Now, Emb: configEmbDefecto(), MCPAuthRead: AuthNone, MCPAuthWrite: AuthToken}
	w.usage = &UsageLog{Dir: filepath.Join(raiz, Dir, UsageDir), Now: func() time.Time { return w.Ahora() }}
	w.leerConfig()
	if f := w.meta("formato"); f != "" && f != FormatoDB {
		return nil, fmt.Errorf("index.db has format %s and this binary uses %s: delete it and run scan", f, FormatoDB)
	}
	w.setMeta("formato", FormatoDB)
	if h := w.meta("esquema_hash"); h != w.Esq.Hash {
		if h != "" {
			if _, err := w.Rederivar(); err != nil {
				return nil, err
			}
		}
		w.setMeta("esquema_hash", w.Esq.Hash)
		w.setMeta("esquema_version", w.Esq.Version)
	}
	return w, nil
}

func (w *Workspace) leerConfig() {
	b, err := os.ReadFile(filepath.Join(w.Raiz, Dir, "config.lnd"))
	if err != nil {
		return
	}
	d := lnd.Parse(string(b))
	for _, bl := range d.Bloques {
		if bl.Tipo == "md" {
			for _, l := range bl.Cuerpo {
				if k, _, ok := strings.Cut(strings.TrimSpace(l), ":"); ok && clavesConfig[strings.TrimSpace(k)] {
					w.avisoConfig(fmt.Sprintf("config key %q is outside any @config block and is ignored; move it before the block's «@@»", strings.TrimSpace(k)))
				}
			}
		}
		if bl.Tipo != "config" {
			continue
		}
		var ext []string
		for _, p := range bl.Props {
			switch p.K {
			case "ignore", "ignorar":
				w.deprecado(p.K, "ignore")
				w.Ignorar = append(w.Ignorar, p.V)
			case "mcp_token":
				w.MCPToken = strings.TrimSpace(p.V)
			case "mcp_token_read":
				w.MCPTokenRead = strings.TrimSpace(p.V)
			case "mcp_auth_read":
				w.MCPAuthRead = nivelAuth(p.K, p.V)
			case "mcp_auth_write":
				w.MCPAuthWrite = nivelAuth(p.K, p.V)
			case "extension":
				ext = append(ext, p.V)
			case "git_blame":
				w.GitBlame = esSi(p.V)
			case "memory_defense":
				v := strings.ToLower(strings.TrimSpace(p.V))
				switch v {
				case DefensaOff, "no", "false", "":
					w.Defensa.Modo = DefensaOff
				case DefensaRedact, DefensaBlock:
					w.Defensa.Modo = v
				case "yes", "si", "sí", "true":
					w.Defensa.Modo = DefensaRedact
				default:
					w.avisoConfig(fmt.Sprintf("memory_defense %q must be off, redact or block; using redact", v))
					w.Defensa.Modo = DefensaRedact
				}
			case "integrity_public_key":
				w.IntegrityPub = strings.TrimSpace(p.V)
			case "integrity_key":
				if v := strings.TrimSpace(p.V); strings.HasPrefix(v, "secret://") {
					w.IntegrityKey = v
				} else {
					w.avisoConfig("integrity_key must be «secret://env/VAR» (never the key itself, never a file in the workspace); ignored")
				}
			case "memory_defense_kinds":
				set, bad := ParseTiposDefensa(p.V)
				for _, b := range bad {
					w.avisoConfig(fmt.Sprintf("memory_defense_kinds: unknown kind %q ignored (all, secrets, pii or: %s,%s)", b, strings.Join(DefensaSecretos, ","), strings.Join(DefensaPII, ",")))
				}
				w.Defensa.Tipos = set
			case "git_blame_email":
				w.GitBlameEmail = esSi(p.V)
			case "embeddings":
				v := strings.ToLower(strings.TrimSpace(p.V))
				w.Emb.Activo = v == "si" || v == "sí" || v == "true" || v == "yes"
			case "rerank":
				w.Rerank.Activo = esSi(p.V)
			case "rerank_url":
				w.Rerank.URL = strings.TrimSpace(p.V)
			case "rerank_model":
				w.Rerank.Modelo = strings.TrimSpace(p.V)
			case "rerank_api_key":
				w.Rerank.APIKey = strings.TrimSpace(p.V)
			case "rerank_top":
				fmt.Sscan(p.V, &w.Rerank.Top)
			case "rerank_timeout":
				if d, err := time.ParseDuration(strings.TrimSpace(p.V)); err == nil && d > 0 {
					w.Rerank.Timeout = d
				} else {
					w.avisoConfig(fmt.Sprintf("rerank_timeout %q is not a duration (e.g. 5s); using 5s", p.V))
				}
			case "embeddings_api_key":
				w.Emb.APIKey = strings.TrimSpace(p.V)
			case "embeddings_basic_auth":
				w.Emb.BasicAuth = strings.TrimSpace(p.V)
			case "embeddings_api_key_header":
				w.Emb.APIKeyHeader = strings.ToLower(strings.TrimSpace(p.V))
			case "embeddings_timeout":
				v := strings.TrimSpace(p.V)
				dur, err := time.ParseDuration(v)
				if err != nil {
					var n int
					if _, e2 := fmt.Sscan(v, &n); e2 == nil {
						dur, err = time.Duration(n)*time.Second, nil
					}
				}
				if err != nil || dur <= 0 {
					w.avisoConfig(fmt.Sprintf("embeddings_timeout %q is not a duration (e.g. 300s or 5m); using the default", v))
				} else {
					w.Emb.Timeout = dur
				}
			case "embeddings_max_chars":
				fmt.Sscan(p.V, &w.Emb.MaxChars)
			case "embeddings_url":
				w.Emb.URL = strings.TrimSpace(p.V)
			case "embeddings_model", "embeddings_modelo":
				w.deprecado(p.K, "embeddings_model")
				w.Emb.Modelo = strings.TrimSpace(p.V)
			case "embeddings_prefix_document":
				v := leerPrefijo(p.V)
				w.Emb.PrefDoc = &v
			case "embeddings_prefix_query":
				v := leerPrefijo(p.V)
				w.Emb.PrefQuery = &v
			case "embeddings_concurrency":
				fmt.Sscan(p.V, &w.Emb.Concurrency)
			case "embeddings_rate":
				fmt.Sscan(p.V, &w.Emb.Rate)
			case "embeddings_fallback":
				v := strings.ToLower(strings.TrimSpace(p.V))
				switch v {
				case FallbackOff, FallbackAuto, FallbackAlways:
					w.Emb.Fallback.Mode = v
				case "no", "false":
					w.Emb.Fallback.Mode = FallbackOff
				default:
					w.avisoConfig(fmt.Sprintf("embeddings_fallback %q must be off, auto or always; using off", v))
				}
			case "embeddings_fallback_url":
				w.Emb.Fallback.URL = strings.TrimSpace(p.V)
			case "embeddings_fallback_model":
				w.Emb.Fallback.Model = strings.TrimSpace(p.V)
			case "embeddings_fallback_api_key":
				w.Emb.Fallback.APIKey = strings.TrimSpace(p.V)
			case "embeddings_fallback_api_key_header":
				w.Emb.Fallback.APIKeyHeader = strings.ToLower(strings.TrimSpace(p.V))
			case "embeddings_fallback_after":
				fmt.Sscan(p.V, &w.Emb.Fallback.After)
			case "embeddings_fallback_cooldown":
				if d, err := time.ParseDuration(strings.TrimSpace(p.V)); err == nil && d > 0 {
					w.Emb.Fallback.Cooldown = d
				} else {
					w.avisoConfig(fmt.Sprintf("embeddings_fallback_cooldown %q is not a duration (e.g. 5m); using 5m", p.V))
				}
			case "embeddings_fallback_min_similarity":
				fmt.Sscan(p.V, &w.Emb.Fallback.MinSim)
			case "embeddings_fallback_backfill":
				v := strings.ToLower(strings.TrimSpace(p.V))
				w.Emb.Fallback.Backfill = v == "yes" || v == "true" || v == "si" || v == "sí"
			case "embeddings_batch", "embeddings_lote":
				w.deprecado(p.K, "embeddings_batch")
				fmt.Sscan(p.V, &w.Emb.Lote)
			default:
				if w.configZip(p.K, p.V) {
					break
				}
				w.avisoConfig(fmt.Sprintf("unknown config key %q is ignored", p.K))
			}
		}
		if len(ext) > 0 {
			w.Ext = ext
		}
	}
	if b, err := os.ReadFile(filepath.Join(w.Raiz, ".lndignore")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				w.Ignorar = append(w.Ignorar, strings.TrimSuffix(l, "/"))
			}
		}
	}
}

// deprecado warns once per old Spanish config key (aliases live for one release).
// clavesConfig: claves conocidas (para avisar si aparecen fuera de @config).
var clavesConfig = map[string]bool{}

func init() {
	for _, k := range strings.Fields("zip zip_max_archive zip_max_total zip_max_entry zip_max_entries zip_max_ratio ignore ignorar memory_defense memory_defense_kinds integrity_public_key integrity_key mcp_token mcp_token_read mcp_auth_read mcp_auth_write extension embeddings embeddings_api_key embeddings_basic_auth embeddings_api_key_header embeddings_timeout embeddings_max_chars embeddings_url embeddings_model embeddings_modelo embeddings_batch embeddings_lote embeddings_prefix_document embeddings_prefix_query embeddings_concurrency embeddings_rate embeddings_fallback embeddings_fallback_url embeddings_fallback_model embeddings_fallback_api_key embeddings_fallback_api_key_header embeddings_fallback_after embeddings_fallback_cooldown embeddings_fallback_min_similarity embeddings_fallback_backfill") {
		clavesConfig[k] = true
	}
}

// avisoConfig: a stderr y a AvisosConfig (para tests y doctor).
func (w *Workspace) avisoConfig(m string) {
	w.AvisosConfig = append(w.AvisosConfig, m)
	fmt.Fprintln(os.Stderr, "warning: "+m)
}

func (w *Workspace) deprecado(k, nuevo string) {
	if k != nuevo {
		fmt.Fprintf(os.Stderr, "warning: config key %q is deprecated, use %q\n", k, nuevo)
	}
}

// Cerrar cierra la base.
func (w *Workspace) Cerrar() error { w.cerrarLectores(); return w.DB.Close() }

func (w *Workspace) meta(k string) string {
	var v string
	w.DB.QueryRow("SELECT v FROM meta WHERE k=?", k).Scan(&v)
	return v
}

func (w *Workspace) setMeta(k, v string) {
	w.DB.Exec("INSERT INTO meta(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v", k, v)
}

// Meta expone un valor de meta.
func (w *Workspace) Meta(k string) string { return w.meta(k) }

// ignorado: compara el nombre y la ruta relativa con cada patrón (glob).
func (w *Workspace) ignorado(rel, nombre string) bool {
	for _, p := range w.Ignorar {
		if p == nombre || p == rel {
			return true
		}
		if !strings.ContainsAny(p, `*?[\`) { // literal: path.Match would only test equality
			if strings.HasPrefix(rel, p+"/") {
				return true
			}
			continue
		}
		if ok, _ := path.Match(p, nombre); ok {
			return true
		}
		if ok, _ := path.Match(p, rel); ok {
			return true
		}
		if strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	return false
}

func (w *Workspace) esLND(nombre string) bool {
	for _, e := range w.Ext {
		if strings.HasSuffix(nombre, e) {
			return true
		}
	}
	return false
}

// Rel convierte una ruta absoluta en relativa a la raíz (con «/»).
func (w *Workspace) Rel(abs string) string {
	if r, ok := strings.CutPrefix(abs, w.Raiz+string(filepath.Separator)); ok && !strings.Contains(r, "..") && filepath.Clean(abs) == abs {
		return filepath.ToSlash(r) // fast path: a clean path under the root (every walked entry)
	}
	r, err := filepath.Rel(w.Raiz, abs)
	if err != nil {
		return abs
	}
	return filepath.ToSlash(r)
}

// ---------- derivación (depende solo de datos guardados + esquema) ----------

type propsJSON = []lnd.Prop

var reRef = regexp.MustCompile(`@\(([\p{L}\p{N}_.#-]+)`)
var reTok = regexp.MustCompile(`^[\p{L}\p{N}_.#-]+$`)
var reSep = regexp.MustCompile(`[,\s]+`)

type relacion struct{ Campo, Tipo, Destino string }
type facetaKV struct{ Clave, Valor string }

type derivado struct {
	Tipo, Familia, Titulo, TextoFTS string
	Facetas                         []facetaKV
	Rels                            []relacion
	Diags                           []esquema.Diag // validación contra el tipo (packs, 1.4)
}

func limpiarRef(x string) string {
	x = strings.TrimPrefix(x, "@(")
	x = strings.TrimSuffix(x, ")")
	return x
}

func derivar(e *esquema.Esquema, tipoCrudo string, props propsJSON, cuerpo string) derivado {
	var d derivado
	d.Tipo = e.TipoCanon(tipoCrudo)
	d.Familia = e.Familia(d.Tipo)
	d.Diags = append(e.ValidarDesde(tipoCrudo, d.Tipo, props), e.Avisos(tipoCrudo, props)...)
	if tipoCrudo == "md" {
		d.Familia = "texto"
	}
	canon := make([]string, len(props))
	for i, p := range props {
		canon[i] = e.CampoCanon(p.K)
	}
	for _, tk := range e.CamposTitulo() {
		for i, p := range props {
			if canon[i] == tk && strings.TrimSpace(p.V) != "" && !p.Multi {
				d.Titulo = strings.TrimSpace(p.V)
				break
			}
		}
		if d.Titulo != "" {
			break
		}
	}
	if d.Titulo == "" {
		for _, l := range strings.Split(cuerpo, "\n") {
			l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#>-*|"))
			if l != "" {
				d.Titulo = l
				break
			}
		}
	}
	if r := []rune(d.Titulo); len(r) > 120 {
		d.Titulo = string(r[:119]) + "…"
	}
	seenRel := map[relacion]bool{}
	addRel := func(r relacion) {
		if r.Destino == "" || seenRel[r] {
			return
		}
		seenRel[r] = true
		d.Rels = append(d.Rels, r)
	}
	capturados := map[string]bool{}
	var sb strings.Builder
	for i, p := range props {
		k := canon[i]
		sb.WriteString(p.V)
		sb.WriteString("\n")
		if e.EsFaceta(d.Tipo, k) && !p.Multi {
			d.Facetas = append(d.Facetas, facetaKV{k, e.ValorCanon(k, p.V)})
		}
		c := e.Campo(k)
		if c == nil || c.Rel == "" {
			continue
		}
		switch c.Modo {
		case "rel":
			f := strings.Fields(p.V)
			if len(f) >= 2 {
				if m := reRef.FindStringSubmatch(p.V); m != nil {
					addRel(relacion{k, e.ValorCanon("rel", f[0]), m[1]})
					capturados[m[1]] = true
				}
			}
		case "ref":
			for _, m := range reRef.FindAllStringSubmatch(p.V, -1) {
				addRel(relacion{k, c.Rel, m[1]})
				capturados[m[1]] = true
			}
		case "id":
			if ms := reRef.FindAllStringSubmatch(p.V, -1); ms != nil {
				for _, m := range ms {
					addRel(relacion{k, c.Rel, m[1]})
					capturados[m[1]] = true
				}
			} else if v := strings.TrimSpace(p.V); reTok.MatchString(v) {
				addRel(relacion{k, c.Rel, v})
			}
		default: // lista
			for _, x := range reSep.Split(p.V, -1) {
				x = limpiarRef(x)
				if x != "" && reTok.MatchString(x) {
					addRel(relacion{k, c.Rel, x})
					capturados[x] = true
				}
			}
		}
	}
	sb.WriteString(cuerpo)
	d.TextoFTS = sb.String()
	for _, m := range reRef.FindAllStringSubmatch(d.TextoFTS, -1) {
		if !capturados[m[1]] {
			addRel(relacion{"", "menciona", m[1]})
		}
	}
	sort.SliceStable(d.Facetas, func(i, j int) bool {
		if d.Facetas[i].Clave != d.Facetas[j].Clave {
			return d.Facetas[i].Clave < d.Facetas[j].Clave
		}
		return d.Facetas[i].Valor < d.Facetas[j].Valor
	})
	return d
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

type ejecutor interface {
	Exec(q string, a ...any) (sql.Result, error)
}

func insertarDerivado(x ejecutor, n int64, id string, d derivado) error {
	if _, err := x.Exec("INSERT INTO bloque_fts(rowid,id,tipo,titulo,texto) VALUES(?,?,?,?,?)", n, id, d.Tipo, d.Titulo, d.TextoFTS); err != nil {
		return err
	}
	for _, f := range d.Facetas {
		if _, err := x.Exec("INSERT INTO faceta(n,clave,valor) VALUES(?,?,?)", n, f.Clave, f.Valor); err != nil {
			return err
		}
	}
	for _, r := range d.Rels {
		if _, err := x.Exec("INSERT INTO rel(n,campo,tipo,destino) VALUES(?,?,?,?)", n, r.Campo, r.Tipo, r.Destino); err != nil {
			return err
		}
	}
	for _, g := range d.Diags {
		if _, err := x.Exec("INSERT INTO diag(n,codigo,campo,mensaje) VALUES(?,?,?,?)", n, g.Code, g.Field, g.Message); err != nil {
			return err
		}
	}
	return nil
}

// Rederivar recalcula tipo canónico, familia, título, facetas, relaciones y FTS
// desde las props guardadas, sin volver a leer ni parsear los .lnd.
func (w *Workspace) Rederivar() (int, error) {
	tx, err := w.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, q := range []string{"DELETE FROM faceta", "DELETE FROM rel", "DELETE FROM diag", "DELETE FROM bloque_fts"} {
		if _, err := tx.Exec(q); err != nil {
			return 0, err
		}
	}
	rows, err := tx.Query("SELECT n, id, tipo_crudo, props, cuerpo FROM bloque ORDER BY n")
	if err != nil {
		return 0, err
	}
	type fila struct {
		n                    int64
		id, tc, props, cuerp string
	}
	var fs []fila
	for rows.Next() {
		var f fila
		rows.Scan(&f.n, &f.id, &f.tc, &f.props, &f.cuerp)
		fs = append(fs, f)
	}
	rows.Close()
	for _, f := range fs {
		var p propsJSON
		json.Unmarshal([]byte(f.props), &p)
		d := derivar(w.Esq, f.tc, p, f.cuerp)
		if _, err := tx.Exec("UPDATE bloque SET tipo=?, familia=?, titulo=?, oculto=? WHERE n=?", d.Tipo, d.Familia, d.Titulo, boolInt(esOculto(p)), f.n); err != nil {
			return 0, err
		}
		if err := insertarDerivado(tx, f.n, f.id, d); err != nil {
			return 0, err
		}
	}
	bumpGen(tx)
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	w.setMeta("esquema_hash", w.Esq.Hash)
	w.setMeta("esquema_version", w.Esq.Version)
	return len(fs), nil
}

func tieneColumna(db *sql.DB, tabla, col string) bool {
	rows, err := db.Query("SELECT name FROM pragma_table_info(?)", tabla)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil && n == col {
			return true
		}
	}
	return false
}

func esSi(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "si" || v == "sí" || v == "true" || v == "yes"
}
