package main

import (
	"database/sql"
	"net/http"
	"os"

	"example.com/shop/api/store"
	"github.com/robfig/cron/v3"
)

var db *sql.DB

type Server struct {
	orders store.OrderStore
	db     *sql.DB
}

func (s *Server) ListOrders(w http.ResponseWriter, r *http.Request) {
	orders, _ := s.orders.All(r.Context())
	for _, o := range orders {
		s.db.QueryRow("SELECT total FROM lines WHERE order_id = $1", o.ID)
	}
}

func (s *Server) CreateOrder(w http.ResponseWriter, r *http.Request) {
	s.orders.Save(r.Context(), store.Order{})
	req, _ := http.NewRequest("POST", os.Getenv("PAYMENTS_URL")+"/charges", nil)
	http.DefaultClient.Do(req)
}

func cleanup() {
	db.Exec("DELETE FROM carts WHERE updated_at < now() - interval '1 day'")
}

func main() {
	db, _ = sql.Open("postgres", os.Getenv("DATABASE_URL"))
	srv := &Server{orders: store.NewPG(db), db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /orders", srv.ListOrders)
	mux.HandleFunc("POST /orders", srv.CreateOrder)
	c := cron.New()
	c.AddFunc("@every 1h", cleanup)
	http.ListenAndServe(":8080", mux)
}
