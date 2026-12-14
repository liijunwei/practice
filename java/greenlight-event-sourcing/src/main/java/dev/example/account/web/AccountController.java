package dev.example.account.web;

import dev.example.account.AccountService;
import dev.example.account.AccountView;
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

@RestController
@RequestMapping("/api/account")
public class AccountController {

    private final AccountService accounts;

    public AccountController(AccountService accounts) {
        this.accounts = accounts;
    }

    @PostMapping
    public ResponseEntity<AccountResponse> createAccount(
            @RequestBody(required = false) CreateAccountRequest request) {
        BigDecimal initialBalance = request == null ? null : request.initialBalance();
        AccountView account = accounts.openAccount(initialBalance);
        return ResponseEntity
                .created(URI.create("/api/account?id=" + account.id()))
                .body(AccountResponse.from(account));
    }

    @GetMapping
    public AccountResponse getAccount(@RequestParam("id") UUID id) {
        return AccountResponse.from(accounts.getAccount(id));
    }
}
