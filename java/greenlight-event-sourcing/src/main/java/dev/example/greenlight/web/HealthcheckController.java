package dev.example.greenlight.web;

import dev.example.greenlight.config.GreenlightProperties;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

import java.util.LinkedHashMap;
import java.util.Map;

@RestController
public class HealthcheckController {

    private final GreenlightProperties properties;

    public HealthcheckController(GreenlightProperties properties) {
        this.properties = properties;
    }

    @GetMapping("/v1/healthcheck")
    public Map<String, Object> healthcheck() {
        Map<String, Object> systemInfo = new LinkedHashMap<>();
        systemInfo.put("environment", properties.getEnvironment());
        systemInfo.put("version", properties.getVersion());

        Map<String, Object> response = new LinkedHashMap<>();
        response.put("status", "available");
        response.put("system_info", systemInfo);
        return response;
    }
}
