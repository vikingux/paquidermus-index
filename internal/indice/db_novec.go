//go:build !vec

package indice

import (
	"context"
	"database/sql"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"
)

// Build describe el binario: estático, sin CGO, sin vectores.
const Build = "estatico (CGO_ENABLED=0, ncruces/go-sqlite3 + FTS5, sin vectores)"

// VecDisponible: false en el build estático.
const VecDisponible = false

func abrirDB(ruta string) (*sql.DB, error) {
	return driver.Open(dsnArchivo(ruta), func(c *sqlite3.Conn) error { return fts5.Register(c) })
}

// VersionVectores devuelve "" en el build sin vectores.
func VersionVectores(db *sql.DB) string { return "" }

// Embeber no existe en el build estático.
func (w *Workspace) Embeber(ctx context.Context, e Embebedor, regenerar bool) (ResumenEmb, error) {
	return ResumenEmb{}, ErrSinVec
}

func (w *Workspace) knn(v []float32, k int) ([]int64, error) { return nil, ErrSinVec }

// ModeloVectores: vacío en el build estático.
func (w *Workspace) ModeloVectores() (string, string) { return "", "" }

// PlanEmbed needs the vec build.
func (w *Workspace) PlanEmbed(model string, regenerate bool) (EmbedPlan, error) {
	return EmbedPlan{}, ErrSinVec
}

// StoreEmbeddings needs the vec build.
func (w *Workspace) StoreEmbeddings(p EmbedPlan, jobs []EmbedJob, vs [][]float32) (int, error) {
	return 0, ErrSinVec
}

// Coverage: blocks only (no vectors in the static build).
func (w *Workspace) Coverage() Coverage {
	var c Coverage
	w.DB.QueryRow("SELECT count(*) FROM bloque WHERE tipo <> 'md'").Scan(&c.Total)
	return c
}

// ProbeSample needs the vec build.
func (w *Workspace) ProbeSample(model string) (string, []float32, error) {
	return "", nil, ErrNoReference
}
