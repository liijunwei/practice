package dev.example.account.web;

import dev.example.account.AccountService;
import dev.example.account.debithold.DebitHold;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

import java.util.UUID;

@RestController
@RequestMapping("/api/debit-hold")
public class DebitHoldController {

    private final AccountService accounts;

    public DebitHoldController(AccountService accounts) {
        this.accounts = accounts;
    }

    @PostMapping
    public ResponseEntity<DebitHoldResponse> createDebitHold(
            @RequestBody CreateDebitHoldRequest request) {
        if (request == null || request.accountId() == null || request.amount() == null) {
            throw new IllegalArgumentException("account_id and amount are required");
        }
        DebitHold hold = accounts.createDebitHold(request.accountId(), request.amount());
        return ResponseEntity
                .status(HttpStatus.CREATED)
                .body(DebitHoldResponse.from(hold));
    }

    @GetMapping
    public DebitHoldResponse getDebitHold(@RequestParam("id") UUID id) {
        return DebitHoldResponse.from(accounts.getDebitHold(id));
    }
}
