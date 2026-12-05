package shop.orders;

public interface PaymentGateway {
    void charge(String userId, double amount);
}
