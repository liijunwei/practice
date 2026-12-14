package dev.example.greenlight.api;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import dev.example.greenlight.movies.MovieRequest;
import dev.example.greenlight.permissions.PermissionRepository;
import dev.example.greenlight.permissions.Permissions;
import dev.example.greenlight.support.PostgresImages;
import dev.example.greenlight.users.ActivateUserRequest;
import dev.example.greenlight.users.AuthenticationRequest;
import dev.example.greenlight.users.RegisterUserRequest;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.boot.testcontainers.service.connection.ServiceConnection;
import org.springframework.http.HttpHeaders;
import org.springframework.http.MediaType;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.MvcResult;
import org.testcontainers.containers.PostgreSQLContainer;
import org.testcontainers.junit.jupiter.Container;
import org.testcontainers.junit.jupiter.Testcontainers;

import java.util.List;
import java.util.UUID;

import static org.hamcrest.Matchers.hasItem;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.delete;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.options;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.header;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

@SpringBootTest(properties = {
        "greenlight.limiter.enabled=false",
        "greenlight.mail.enabled=false"
})
@AutoConfigureMockMvc
@Testcontainers(disabledWithoutDocker = true)
class GreenlightApiIntegrationTest {

    @Container
    @ServiceConnection
    static final PostgreSQLContainer<?> POSTGRES = new PostgreSQLContainer<>(PostgresImages.get());

    @Autowired
    MockMvc mockMvc;
    @Autowired
    ObjectMapper objectMapper;
    @Autowired
    PermissionRepository permissionRepository;

    @Test
    void registrationActivationAndAuthenticationFlow() throws Exception {
        String email = uniqueEmail();
        JsonNode registered = register(email, "pa55word");

        JsonNode user = registered.get("user");
        assertEquals("pending", user.get("status").asText());
        assertEquals(1, user.get("version").asInt());
        assertFalse(user.has("password"));
        String activationToken = registered.get("activation_token").asText();
        assertEquals(26, activationToken.length());

        String pendingToken = login(email, "pa55word");
        mockMvc.perform(get("/v1/movies")
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + pendingToken))
                .andExpect(status().isForbidden());

        mockMvc.perform(put("/v1/users/activated")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new ActivateUserRequest(activationToken))))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.user.status").value("activated"))
                .andExpect(jsonPath("$.user.version").value(2));

        mockMvc.perform(put("/v1/users/activated")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new ActivateUserRequest(activationToken))))
                .andExpect(status().isUnprocessableEntity())
                .andExpect(jsonPath("$.error.token").value("invalid or expired activation token"));

        mockMvc.perform(get("/v1/movies")
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + pendingToken))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.movies").isArray())
                .andExpect(jsonPath("$.metadata.total_records").isNumber());
    }

    @Test
    void moviesRequireWritePermissionAndSupportCrud() throws Exception {
        TestUser user = registerAndActivate();
        String title = "Movie " + UUID.randomUUID();
        MovieRequest createRequest = new MovieRequest(title, 2020, 120, List.of("sci-fi", "drama"));

        mockMvc.perform(get("/v1/movies")
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken()))
                .andExpect(status().isOk());

        mockMvc.perform(post("/v1/movies")
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken())
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(createRequest)))
                .andExpect(status().isForbidden())
                .andExpect(jsonPath("$.error").value(
                        "your user account doesn't have necessary permissions to access this resource"));

        permissionRepository.addForUser(user.userId(), Permissions.MOVIES_WRITE);

        mockMvc.perform(post("/v1/movies")
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken())
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new MovieRequest(null, null, null, null))))
                .andExpect(status().isUnprocessableEntity())
                .andExpect(jsonPath("$.error.title").value("must be provided"))
                .andExpect(jsonPath("$.error.year").value("must be provided"));

        MvcResult created = mockMvc.perform(post("/v1/movies")
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken())
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(createRequest)))
                .andExpect(status().isCreated())
                .andExpect(header().exists("Location"))
                .andExpect(jsonPath("$.movie.title").value(title))
                .andExpect(jsonPath("$.movie.year").value(2020))
                .andExpect(jsonPath("$.movie.runtime").value(120))
                .andExpect(jsonPath("$.movie.version").value(1))
                .andExpect(jsonPath("$.movie.genres", hasItem("sci-fi")))
                .andExpect(jsonPath("$.movie.created_at").doesNotExist())
                .andReturn();
        long movieId = objectMapper.readTree(created.getResponse().getContentAsString())
                .get("movie").get("id").asLong();

        mockMvc.perform(get("/v1/movies")
                        .param("title", title)
                        .param("genres", "sci-fi")
                        .param("page", "1")
                        .param("page_size", "10")
                        .param("sort", "-id")
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken()))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.movies.length()").value(1))
                .andExpect(jsonPath("$.movies[0].title").value(title))
                .andExpect(jsonPath("$.metadata.current_page").value(1))
                .andExpect(jsonPath("$.metadata.page_size").value(10))
                .andExpect(jsonPath("$.metadata.first_page").value(1))
                .andExpect(jsonPath("$.metadata.last_page").value(1))
                .andExpect(jsonPath("$.metadata.total_records").value(1));

        mockMvc.perform(get("/v1/movies/{id}", movieId)
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken()))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.movie.id").value(movieId));

        String updatedTitle = title + " updated";
        mockMvc.perform(put("/v1/movies/{id}", movieId)
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken())
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new MovieRequest(updatedTitle, 2021, 130, List.of("action")))))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.movie.title").value(updatedTitle))
                .andExpect(jsonPath("$.movie.version").value(2));

        mockMvc.perform(delete("/v1/movies/{id}", movieId)
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken()))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.movie").value("movie deleted"));

        mockMvc.perform(get("/v1/movies/{id}", movieId)
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken()))
                .andExpect(status().isNotFound())
                .andExpect(jsonPath("$.error").value("resource not found"));
    }

    @Test
    void invalidFiltersAreRejected() throws Exception {
        TestUser user = registerAndActivate();

        mockMvc.perform(get("/v1/movies")
                        .param("page", "0")
                        .param("page_size", "101")
                        .param("sort", "password")
                        .header(HttpHeaders.AUTHORIZATION, "Bearer " + user.authToken()))
                .andExpect(status().isUnprocessableEntity())
                .andExpect(jsonPath("$.error.page").value("must be greater than zero"))
                .andExpect(jsonPath("$.error.page_size").value("must be a maximum of 100"))
                .andExpect(jsonPath("$.error.sort").value("invalid sort value"));
    }

    @Test
    void authenticationFailuresUseExpectedStatusCodes() throws Exception {
        String email = uniqueEmail();
        register(email, "pa55word");

        mockMvc.perform(post("/v1/tokens/authentication")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new AuthenticationRequest(email, "wrongpassword"))))
                .andExpect(status().isUnauthorized())
                .andExpect(jsonPath("$.error").value("invalid authentication credentials"));

        mockMvc.perform(post("/v1/tokens/authentication")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new AuthenticationRequest("missing-" + email, "pa55word"))))
                .andExpect(status().isUnauthorized());

        mockMvc.perform(get("/v1/movies"))
                .andExpect(status().isUnauthorized())
                .andExpect(jsonPath("$.error")
                        .value("you must be authenticated to access this resource"));

        mockMvc.perform(get("/v1/movies")
                        .header(HttpHeaders.AUTHORIZATION, "Bearer abc"))
                .andExpect(status().isUnauthorized())
                .andExpect(header().string(HttpHeaders.WWW_AUTHENTICATE, "Bearer"))
                .andExpect(jsonPath("$.error").value("invalid or missing authentication token"));
    }

    @Test
    void duplicateEmailAndRegistrationValidationAreRejected() throws Exception {
        String email = uniqueEmail();
        register(email, "pa55word");

        mockMvc.perform(post("/v1/users")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new RegisterUserRequest("Another Name", email, "pa55word"))))
                .andExpect(status().isUnprocessableEntity())
                .andExpect(jsonPath("$.error.email").value("email already taken"));

        mockMvc.perform(post("/v1/users")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new RegisterUserRequest("", "invalid", "short"))))
                .andExpect(status().isUnprocessableEntity())
                .andExpect(jsonPath("$.error.name").value("must present"))
                .andExpect(jsonPath("$.error.email").value("must be a valid email address"))
                .andExpect(jsonPath("$.error.password").value("length must >= 8"));
    }

    @Test
    void healthcheckReportsEnvironmentAndVersion() throws Exception {
        mockMvc.perform(get("/v1/healthcheck"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.status").value("available"))
                .andExpect(jsonPath("$.system_info.environment").value("development"))
                .andExpect(jsonPath("$.system_info.version").value("1.0.0"));
    }

    @Test
    void trustedCorsPreflightIsAllowedAndUntrustedOriginIsNotEchoed() throws Exception {
        mockMvc.perform(options("/v1/movies")
                        .header(HttpHeaders.ORIGIN, "http://localhost:9000")
                        .header("Access-Control-Request-Method", "GET"))
                .andExpect(status().isOk())
                .andExpect(header().string(HttpHeaders.ACCESS_CONTROL_ALLOW_ORIGIN,
                        "http://localhost:9000"))
                .andExpect(header().exists(HttpHeaders.ACCESS_CONTROL_ALLOW_METHODS));

        mockMvc.perform(options("/v1/movies")
                        .header(HttpHeaders.ORIGIN, "http://evil.example")
                        .header("Access-Control-Request-Method", "GET"))
                .andExpect(header().doesNotExist(HttpHeaders.ACCESS_CONTROL_ALLOW_ORIGIN));
    }

    private TestUser registerAndActivate() throws Exception {
        String email = uniqueEmail();
        JsonNode registered = register(email, "pa55word");
        long userId = registered.get("user").get("id").asLong();
        String activationToken = registered.get("activation_token").asText();

        mockMvc.perform(put("/v1/users/activated")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new ActivateUserRequest(activationToken))))
                .andExpect(status().isOk());

        String authToken = login(email, "pa55word");
        return new TestUser(userId, email, authToken);
    }

    private JsonNode register(String email, String password) throws Exception {
        MvcResult result = mockMvc.perform(post("/v1/users")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new RegisterUserRequest("Test User", email, password))))
                .andExpect(status().isAccepted())
                .andReturn();
        return objectMapper.readTree(result.getResponse().getContentAsString());
    }

    private String login(String email, String password) throws Exception {
        MvcResult result = mockMvc.perform(post("/v1/tokens/authentication")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(json(new AuthenticationRequest(email, password))))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.authentication_token.expire_at").exists())
                .andReturn();
        JsonNode body = objectMapper.readTree(result.getResponse().getContentAsString());
        String token = body.get("authentication_token").get("token").asText();
        assertEquals(26, token.length());
        return token;
    }

    private String json(Object value) throws Exception {
        return objectMapper.writeValueAsString(value);
    }

    private static String uniqueEmail() {
        return "api-" + UUID.randomUUID() + "@example.com";
    }

    private record TestUser(long userId, String email, String authToken) {
    }
}
