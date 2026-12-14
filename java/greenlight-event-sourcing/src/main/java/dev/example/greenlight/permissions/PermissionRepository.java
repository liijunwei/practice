package dev.example.greenlight.permissions;

import org.springframework.jdbc.core.JdbcOperations;
import org.springframework.stereotype.Repository;

import java.util.LinkedHashSet;
import java.util.List;
import java.util.Objects;
import java.util.Set;

@Repository
public class PermissionRepository {

    private final JdbcOperations jdbc;

    public PermissionRepository(JdbcOperations jdbc) {
        this.jdbc = Objects.requireNonNull(jdbc, "jdbc");
    }

    public Set<String> findAllForUser(long userId) {
        List<String> codes = jdbc.queryForList(
                "SELECT p.code FROM permissions p "
                        + "INNER JOIN user_permissions up ON up.permission_id = p.id "
                        + "WHERE up.user_id = ?",
                String.class,
                userId);
        return new LinkedHashSet<>(codes);
    }

    public void addForUser(long userId, String... codes) {
        for (String code : codes) {
            Objects.requireNonNull(code, "code");
            jdbc.update(
                    "INSERT INTO user_permissions (user_id, permission_id) "
                            + "SELECT ?, id FROM permissions WHERE code = ? "
                            + "ON CONFLICT DO NOTHING",
                    userId,
                    code);
        }
    }
}
