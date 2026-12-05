package shop.orders;

import org.springframework.kafka.core.KafkaTemplate;
import org.springframework.web.bind.annotation.*;

@RestController
@RequestMapping("/orders")
public class OrderController {
    private final CartValidator validator;
    private final PricingEngine pricing;
    private final PaymentGateway payments;
    private final OrderRepository repository;
    private final KafkaTemplate<String, String> kafkaTemplate;

    public OrderController(CartValidator validator, PricingEngine pricing, PaymentGateway payments,
                           OrderRepository repository, KafkaTemplate<String, String> kafkaTemplate) {
        this.validator = validator;
        this.pricing = pricing;
        this.payments = payments;
        this.repository = repository;
        this.kafkaTemplate = kafkaTemplate;
    }

    @PostMapping
    public Order createOrder(@RequestBody Cart cart) {
        validator.validate(cart);
        double total = pricing.applyDiscounts(cart);
        payments.charge(cart.getUserId(), total);
        Order order = repository.save(new Order(cart, total));
        kafkaTemplate.send("order-events", order.getId());
        return order;
    }
}
