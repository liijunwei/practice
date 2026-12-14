package dev.example.greenlight.web;

import dev.example.greenlight.eventsourcing.AggregateNotFoundException;
import dev.example.greenlight.eventsourcing.EventVersionConflictException;
import dev.example.greenlight.eventsourcing.example.NotEnoughBalanceException;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.http.converter.HttpMessageNotReadableException;
import org.springframework.web.bind.MissingServletRequestParameterException;
import org.springframework.web.bind.annotation.ExceptionHandler;
import org.springframework.web.bind.annotation.RestControllerAdvice;
import org.springframework.web.method.annotation.MethodArgumentTypeMismatchException;

import java.util.Map;

@RestControllerAdvice
public class ApiExceptionHandler {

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
