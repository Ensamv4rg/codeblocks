package shop.orders;

import io.github.resilience4j.retry.annotation.Retry;
import org.springframework.web.client.RestTemplate;

public class HttpPaymentGateway implements PaymentGateway {
    private final RestTemplate restTemplate = new RestTemplate();

    @Override
    @Retry(name = "payments")
    public void charge(String userId, double amount) {
        restTemplate.postForObject("http://payments:5000/payments/charge", new ChargeRequest(userId, amount), Void.class);
    }
}
