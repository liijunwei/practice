package dev.example.greenlight.web;

import dev.example.greenlight.auth.AuthenticationRequiredException;
import dev.example.greenlight.auth.InactiveAccountException;
import dev.example.greenlight.auth.InvalidAuthenticationTokenException;
import dev.example.greenlight.auth.InvalidCredentialsException;
import dev.example.greenlight.auth.NotPermittedException;
import dev.example.greenlight.common.NotFoundException;
import dev.example.greenlight.common.StaleObjectException;
import dev.example.greenlight.common.ValidationException;
import dev.example.greenlight.eventsourcing.AggregateNotFoundException;
import dev.example.greenlight.eventsourcing.EventVersionConflictException;
import dev.example.greenlight.eventsourcing.example.NotEnoughBalanceException;
import dev.example.greenlight.users.DuplicateEmailException;
import org.springframework.http.HttpStatus;
import org.springframework.http.HttpHeaders;
import org.springframework.http.ResponseEntity;
import org.springframework.http.converter.HttpMessageNotReadableException;
import org.springframework.web.bind.MissingServletRequestParameterException;
import org.springframework.web.bind.annotation.ExceptionHandler;
import org.springframework.web.bind.annotation.RestControllerAdvice;
import org.springframework.web.method.annotation.MethodArgumentTypeMismatchException;

import java.util.Map;

@RestControllerAdvice
public class ApiExceptionHandler {

    @ExceptionHandler(ValidationException.class)
    public ResponseEntity<Map<String, Object>> validation(ValidationException exception) {
        return error(HttpStatus.UNPROCESSABLE_ENTITY, exception.errors());
    }

    @ExceptionHandler(DuplicateEmailException.class)
    public ResponseEntity<Map<String, Object>> duplicateEmail(DuplicateEmailException exception) {
        return error(HttpStatus.UNPROCESSABLE_ENTITY, Map.of("email", "email already taken"));
    }

    @ExceptionHandler(NotFoundException.class)
    public ResponseEntity<Map<String, Object>> notFound(NotFoundException exception) {
        return error(HttpStatus.NOT_FOUND, "resource not found");
    }

    @ExceptionHandler(InvalidAuthenticationTokenException.class)
    public ResponseEntity<Map<String, Object>> invalidAuthenticationToken(
            InvalidAuthenticationTokenException exception) {
        return ResponseEntity
                .status(HttpStatus.UNAUTHORIZED)
                .header(HttpHeaders.WWW_AUTHENTICATE, "Bearer")
                .body(Map.of("error", "invalid or missing authentication token"));
    }

    @ExceptionHandler(InvalidCredentialsException.class)
    public ResponseEntity<Map<String, Object>> invalidCredentials(InvalidCredentialsException exception) {
        return error(HttpStatus.UNAUTHORIZED, "invalid authentication credentials");
    }

    @ExceptionHandler(AuthenticationRequiredException.class)
    public ResponseEntity<Map<String, Object>> authenticationRequired(
            AuthenticationRequiredException exception) {
        return error(HttpStatus.UNAUTHORIZED, "you must be authenticated to access this resource");
    }

    @ExceptionHandler(InactiveAccountException.class)
    public ResponseEntity<Map<String, Object>> inactiveAccount(InactiveAccountException exception) {
        return error(HttpStatus.FORBIDDEN, "your user account must be activated to access this resource");
    }

    @ExceptionHandler(NotPermittedException.class)
    public ResponseEntity<Map<String, Object>> notPermitted(NotPermittedException exception) {
        return error(HttpStatus.FORBIDDEN,
                "your user account doesn't have necessary permissions to access this resource");
    }

    @ExceptionHandler(StaleObjectException.class)
    public ResponseEntity<Map<String, Object>> staleObject(StaleObjectException exception) {
        return error(HttpStatus.CONFLICT, "unable to update a stale object, please try again");
    }

    @ExceptionHandler(AggregateNotFoundException.class)
    public ResponseEntity<Map<String, Object>> aggregateNotFound(AggregateNotFoundException exception) {
        return error(HttpStatus.NOT_FOUND, "resource not found");
    }

    @ExceptionHandler(EventVersionConflictException.class)
    public ResponseEntity<Map<String, Object>> versionConflict(EventVersionConflictException exception) {
        return error(HttpStatus.CONFLICT, "unable to update a stale object, please try again");
    }

    @ExceptionHandler(NotEnoughBalanceException.class)
    public ResponseEntity<Map<String, Object>> notEnoughBalance(NotEnoughBalanceException exception) {
        return error(HttpStatus.BAD_REQUEST, exception.getMessage());
    }

    @ExceptionHandler(IllegalArgumentException.class)
    public ResponseEntity<Map<String, Object>> badRequest(IllegalArgumentException exception) {
        return error(HttpStatus.BAD_REQUEST, exception.getMessage());
    }

    @ExceptionHandler({
            HttpMessageNotReadableException.class,
            MethodArgumentTypeMismatchException.class,
            MissingServletRequestParameterException.class
    })
    public ResponseEntity<Map<String, Object>> malformedRequest(Exception exception) {
        return error(HttpStatus.BAD_REQUEST, "invalid request");
    }

    private static ResponseEntity<Map<String, Object>> error(HttpStatus status, Object message) {
        return ResponseEntity.status(status).body(Map.of("error", message));
    }
}
