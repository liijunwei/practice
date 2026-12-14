package dev.example.greenlight.users;

import dev.example.greenlight.config.GreenlightProperties;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

import java.util.Map;

@RestController
@RequestMapping("/v1/users")
public class UserController {

    private final UserService users;
    private final GreenlightProperties properties;

    public UserController(UserService users, GreenlightProperties properties) {
        this.users = users;
        this.properties = properties;
    }

    @PostMapping
    public ResponseEntity<RegisterUserResponse> register(@RequestBody RegisterUserRequest request) {
        RegistrationResult result = users.register(request);
        String activationToken = properties.getMail().isEnabled()
                ? null
                : result.activationToken();
        return ResponseEntity
                .status(HttpStatus.ACCEPTED)
                .body(new RegisterUserResponse(UserResponse.from(result.user()), activationToken));
    }

    @PutMapping("/activated")
    public Map<String, Object> activate(@RequestBody ActivateUserRequest request) {
        User user = users.activate(request == null ? null : request.token());
        return Map.of("user", UserResponse.from(user));
    }
}
