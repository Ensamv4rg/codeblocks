package shop.orders;

import java.util.List;

public class PricingEngine {
    private final List<Promotion> promotions;

    public PricingEngine(List<Promotion> promotions) {
        this.promotions = promotions;
    }

    public double applyDiscounts(Cart cart) {
        double total = 0;
        for (CartLine line : cart.getLines()) {
            double price = line.getPrice();
            for (Promotion promo : promotions) {
                if (promo.appliesTo(line)) {
                    price = promo.apply(price);
                }
            }
            total += price;
        }
        return total;
    }
}
