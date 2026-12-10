use reqwest::Client;

pub struct Feed {
    client: Client,
    base: String,
}

impl Feed {
    pub fn new() -> Self {
        Feed { client: Client::new(), base: std::env::var("FEED_URL").unwrap() }
    }

    pub async fn latest(&self) -> String {
        self.client.get(format!("{}/latest", self.base)).send().await.unwrap().text().await.unwrap()
    }
}

pub async fn refresh(_pool: &sqlx::PgPool) {
    let feed = Feed::new();
    for _ in 0..3 {
        feed.latest().await;
    }
}

pub fn fib(n: u64) -> u64 {
    if n < 2 {
        return n;
    }
    fib(n - 1) + fib(n - 2)
}
