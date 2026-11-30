package httpapi

import (
	"net/http"
	"strconv"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
)

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// GET /api/v1/me → the caller, their household and its members.
func (s *Server) me(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	h, err := s.svc.Household(r.Context(), actor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	members, err := s.svc.Members(r.Context(), actor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": actor, "household": h, "members": members})
}

func (s *Server) listCategories(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	cats, err := s.svc.Categories(r.Context(), actor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": cats})
}

func (s *Server) createCategory(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	var in ledger.NewCategory
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := s.svc.AddCategory(r.Context(), actor, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// GET /api/v1/transactions?month=2026-11&from=&to=&kind=&category_id=&member_id=&limit=
func (s *Server) listTransactions(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	q := r.URL.Query()
	f := ledger.Filter{
		From: q.Get("from"), To: q.Get("to"), Kind: ledger.Kind(q.Get("kind")),
		CategoryID: q.Get("category_id"), MemberID: q.Get("member_id"),
	}
	if month := q.Get("month"); month != "" {
		from, to, err := ledger.MonthRange(month)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		f.From, f.To = from, to
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			s.fail(w, r, &ledger.ValidationError{Field: "limit", Message: "must be a number"})
			return
		}
		f.Limit = n
	}
	txs, err := s.svc.Transactions(r.Context(), actor, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"transactions": txs})
}

func (s *Server) createTransaction(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	var in ledger.NewTransaction
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	t, err := s.svc.AddTransaction(r.Context(), actor, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) getTransaction(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	t, err := s.svc.GetTransaction(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) updateTransaction(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	var p ledger.TransactionPatch
	if err := decode(w, r, &p); err != nil {
		s.fail(w, r, err)
		return
	}
	t, err := s.svc.UpdateTransaction(r.Context(), actor, r.PathValue("id"), p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) deleteTransaction(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	t, err := s.svc.DeleteTransaction(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) restoreTransaction(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	t, err := s.svc.RestoreTransaction(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// POST /api/v1/undo → soft-deletes the caller's most recent entry.
func (s *Server) undo(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	t, err := s.svc.Undo(r.Context(), actor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// GET /api/v1/summary?period=day|month&date=2026-11-30
func (s *Server) summary(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	q := r.URL.Query()
	sum, err := s.svc.Summary(r.Context(), actor, q.Get("period"), q.Get("date"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

// GET /api/v1/summary/categories?month=2026-11&kind=expense
func (s *Server) categoryTotals(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	q := r.URL.Query()
	totals, err := s.svc.CategoryTotals(r.Context(), actor, q.Get("month"), ledger.Kind(q.Get("kind")))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": totals})
}

// POST /api/v1/discord/link-code → a one-time code to type in Discord.
func (s *Server) discordLinkCode(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	code, expires, err := s.svc.NewDiscordLinkCode(r.Context(), actor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code": code, "expires_at": expires, "command": "/link code:" + code,
	})
}

// DELETE /api/v1/discord/link → disconnects the caller's Discord account.
func (s *Server) discordUnlink(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	if err := s.svc.UnlinkDiscord(r.Context(), actor); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
