package dev.example.greenlight.tokens;

import dev.example.greenlight.users.AuthenticationRequest;
import dev.example.greenlight.users.UserService;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

import java.util.Map;

@RestController
@RequestMapping("/v1/tokens")
public class TokenController {

    private final UserService users;

    public TokenController(UserService users) {
        this.users = users;
    }

    @PostMapping("/authentication")
    public ResponseEntity<Map<String, Object>> authenticate(
            @RequestBody AuthenticationRequest request) {
        IssuedToken token = users.authenticate(request);
        return ResponseEntity
                .status(HttpStatus.CREATED)
                .body(Map.of("authentication_token", TokenResponse.from(token)));
    }
}
