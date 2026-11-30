package d1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQuerySendsSQLAndParams(t *testing.T) {
	var got request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/accounts/acc/d1/database/db/query" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer secret" {
			t.Errorf("authorization = %q", auth)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(`{"success":true,"errors":[],"result":[{"success":true,
			"results":[{"id":"tx_1","amount":4500}],"meta":{"changes":0}}]}`))
	}))
	defer srv.Close()

	c := New("acc", "db", "secret", WithBaseURL(srv.URL))
	rows, err := c.Query(context.Background(), "SELECT id, amount FROM t WHERE a = ? AND b = ?", "x", int64(42))
	if err != nil {
		t.Fatal(err)
	}
	if got.SQL != "SELECT id, amount FROM t WHERE a = ? AND b = ?" {
		t.Errorf("sql = %q", got.SQL)
	}
	if strings.Join(got.Params, ",") != "x,42" {
		t.Errorf("params = %v", got.Params)
	}
	if len(rows) != 1 || rows[0].String("id") != "tx_1" {
		t.Fatalf("rows = %v", rows)
	}
	if amount, err := rows[0].Int("amount"); err != nil || amount != 4500 {
		t.Errorf("amount = %d, %v", amount, err)
	}
}

func TestExecReturnsChanges(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":true,"errors":[],"result":[{"success":true,"results":[],"meta":{"changes":3}}]}`))
	}))
	defer srv.Close()

	n, err := New("a", "b", "t", WithBaseURL(srv.URL)).Exec(context.Background(), "UPDATE t SET x = 1")
	if err != nil || n != 3 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
}

func TestAPIErrorIsReturned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"success":false,"errors":[{"code":7500,"message":"no such table: nope"}],"result":[]}`))
	}))
	defer srv.Close()

	_, err := New("a", "b", "t", WithBaseURL(srv.URL)).Query(context.Background(), "SELECT * FROM nope")
	if err == nil || !strings.Contains(err.Error(), "no such table") {
		t.Fatalf("err = %v", err)
	}
}

func TestUnsupportedParam(t *testing.T) {
	_, err := New("a", "b", "t").Query(context.Background(), "SELECT ?", 1.5)
	if err == nil {
		t.Fatal("want error for float param")
	}
}
