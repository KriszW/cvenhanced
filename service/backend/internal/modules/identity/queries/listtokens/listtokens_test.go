package listtokens

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Tokens created in the same microsecond still page in a stable order (by id), each once.
func TestPagingIsStableWithEqualTimes(t *testing.T) {
	s := storetest.New()
	owner := uuid.Must(uuid.NewV7())
	same := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	var want []string
	_ = s.InTx(context.Background(), func(ctx context.Context, tx store.Tx) error {
		for i := range 7 {
			tok := domain.Token{ID: uuid.Must(uuid.NewV7()), OwnerID: owner, Name: string(rune('a' + i)), Hash: "h", DisplayPrefix: "abcdefgh", CreatedAt: same}
			if i == 6 {
				tok.CreatedAt = same.Add(time.Second)
			}
			want = append([]string{tok.Name}, want...)
			if err := tx.InsertToken(ctx, tok); err != nil {
				return err
			}
		}
		// Someone else's token never shows.
		return tx.InsertToken(ctx, domain.Token{ID: uuid.Must(uuid.NewV7()), OwnerID: uuid.Must(uuid.NewV7()), Name: "x", CreatedAt: same})
	})
	h := New(s)
	var got []string
	var before *paging.Cursor
	for range 10 {
		out, err := h.query(context.Background(), Input{OwnerID: owner, Page: paging.Request{Limit: 3, Before: before}})
		if err != nil {
			t.Fatal(err)
		}
		for _, tok := range out.Items {
			got = append(got, tok.Name)
		}
		if out.NextCursor == nil {
			break
		}
		c, err := paging.Decode(*out.NextCursor)
		if err != nil {
			t.Fatal(err)
		}
		before = &c
	}
	if strings.Join(got, "") != strings.Join(want, "") {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestToAPINeverCarriesTheHash(t *testing.T) {
	tok := domain.Token{ID: uuid.Must(uuid.NewV7()), Name: "n", Hash: strings.Repeat("a", 64), DisplayPrefix: "abcdefgh"}
	got := ToAPI(tok)
	if got.Id != tok.ID || got.Name != "n" || got.DisplayPrefix != "abcdefgh" {
		t.Errorf("got %+v", got)
	}
}
