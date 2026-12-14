package dev.example.greenlight.eventsourcing.example.web;

import dev.example.greenlight.eventsourcing.example.EventsourcingExampleService;
import dev.example.greenlight.eventsourcing.example.account.Account;
import dev.example.greenlight.eventsourcing.example.debithold.DebitHold;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

import java.math.BigDecimal;
import java.net.URI;
import java.util.UUID;

/**
 * HTTP surface of the event-sourcing example, matching the Go example's
 * {@code /api/account} and {@code /api/debit-hold} endpoints.
 */
@RestController
@RequestMapping("/api")
public class EventsourcingExampleController {

    private final EventsourcingExampleService service;

    public EventsourcingExampleController(EventsourcingExampleService service) {
        this.service = service;
    }

    @PostMapping("/account")
    public ResponseEntity<AccountResponse> createAccount(
            @RequestBody(required = false) CreateAccountRequest request) {
        BigDecimal initialBalance = request == null ? null : request.initialBalance();
        Account account = service.openAccount(initialBalance);
        return ResponseEntity
                .created(URI.create("/api/account?id=" + account.aggregateId()))
                .body(AccountResponse.from(account));
    }

    @GetMapping("/account")
    public AccountResponse getAccount(@RequestParam("id") UUID id) {
        return AccountResponse.from(service.getAccount(id));
    }

    @PostMapping("/debit-hold")
    public ResponseEntity<DebitHoldResponse> createDebitHold(
            @RequestBody CreateDebitHoldRequest request) {
        if (request == null || request.accountId() == null || request.amount() == null) {
            throw new IllegalArgumentException("account_id and amount are required");
        }
        DebitHold hold = service.createDebitHold(request.accountId(), request.amount());
        return ResponseEntity
                .status(HttpStatus.CREATED)
                .body(DebitHoldResponse.from(hold));
    }

    @GetMapping("/debit-hold")
    public DebitHoldResponse getDebitHold(@RequestParam("id") UUID id) {
        return DebitHoldResponse.from(service.getDebitHold(id));
    }
}
