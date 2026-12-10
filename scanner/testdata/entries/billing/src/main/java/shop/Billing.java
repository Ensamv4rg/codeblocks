package shop;

import org.springframework.kafka.annotation.KafkaListener;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Service;

@Service
public class Billing {
    private final InvoiceRepository invoices;

    public Billing(InvoiceRepository invoices) { this.invoices = invoices; }

    @Scheduled(fixedRate = 300000)
    public void sendReminders() { invoices.findAll(); }

    @KafkaListener(topics = "payments")
    public void onPayment(String message) { invoices.save(null); }
}
