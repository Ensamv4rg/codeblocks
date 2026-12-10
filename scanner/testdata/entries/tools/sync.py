import requests
import schedule


def sync_prices():
    requests.get("https://prices.example.org/latest")


def main():
    schedule.every(10).minutes.do(sync_prices)
    requests.post("https://prices.example.org/warmup")


if __name__ == "__main__":
    main()
