package dev.example.greenlight.users;

import com.fasterxml.jackson.annotation.JsonInclude;

@JsonInclude(JsonInclude.Include.NON_NULL)
public record RegisterUserResponse(UserResponse user, String activationToken) {
}
