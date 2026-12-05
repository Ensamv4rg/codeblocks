package shop.orders;

import org.springframework.web.client.RestTemplate;

public class CartValidator {
    private final RestTemplate restTemplate = new RestTemplate();

    public void validate(Cart cart) {
        for (CartLine line : cart.getLines()) {
            Product p = restTemplate.getForObject("http://catalog:8000/products/{id}", Product.class, line.getProductId());
            if (p == null) {
                throw new IllegalArgumentException("unknown product");
            }
        }
    }
}
