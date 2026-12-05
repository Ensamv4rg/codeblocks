package shop.orders;

public class FakePaymentGateway implements PaymentGateway {
    @Override
    public void charge(String userId, double amount) {
        System.out.println("charged " + amount);
    }
}
