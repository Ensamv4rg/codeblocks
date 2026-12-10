use axum::{routing::get, Router};
use sqlx::PgPool;

mod pricing;

async fn health() -> &'static str {
    "ok"
}

async fn list_prices(pool: PgPool) -> String {
    let _rows = sqlx::query("SELECT * FROM prices").fetch_all(&pool).await;
    pricing::refresh(&pool).await;
    String::new()
}

#[tokio::main]
async fn main() {
    let _app = Router::new()
        .route("/health", get(health))
        .route("/prices", get(list_prices));
}
