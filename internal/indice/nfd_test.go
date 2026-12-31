package indice

import "testing"

// TestFtsQueryNFD: la consulta llega en NFD (tilde descompuesta: «corazo\u0301n»)
// o en NFC («corazón»). El índice tokeniza con unicode61 remove_diacritics 2,
// así que las dos formas tienen que producir el MISMO término y la MISMA
// consulta (AND), y no degradar a OR en silencio.
func TestFtsQueryNFD(t *testing.T) {
	nfc := "corazón jardín"
	nfd := "corazo\u0301n jardi\u0301n"
	if a, b := ftsQuery(nfc, " AND "), ftsQuery(nfd, " AND "); a != b {
		t.Fatalf("NFC y NFD dan consultas distintas:\n NFC %q\n NFD %q", a, b)
	}
	if got, want := ftsQuery(nfc, " AND "), `"corazon"* AND "jardin"*`; got != want {
		t.Fatalf("ftsQuery = %q, want %q", got, want)
	}
	// mayúsculas y sin tilde también dan lo mismo
	if got := ftsQuery("CORAZON JARDIN", " AND "); got != `"corazon"* AND "jardin"*` {
		t.Fatalf("mayúsculas sin tilde: %q", got)
	}
	// sinTildes no toca guiones ni guion bajo
	if got := ftsQuery("corazon-rapido", " AND "); got != `"corazon-rapido"*` {
		t.Fatalf("el guion se perdió: %q", got)
	}
}
