import os


class Settings:
    def __init__(self):
        self.payments_url = os.environ.get(self.name_of("pay"))
        self.ledger_url = load_secret("ledger")


settings = Settings()
