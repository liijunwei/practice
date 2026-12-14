package dev.example.account.persistence;

import org.apache.ibatis.annotations.Mapper;
import org.apache.ibatis.annotations.Param;

import java.math.BigDecimal;
import java.time.OffsetDateTime;

@Mapper
public interface AccountMapper {

    AccountRow findById(@Param("id") String id);

    /**
     * Returns the account id and locks its projection row, or null when the
     * account does not exist.
     */
    String lockById(@Param("id") String id);

    int insert(
            @Param("id") String id,
            @Param("balance") BigDecimal balance,
            @Param("available") BigDecimal available,
            @Param("pending") BigDecimal pending,
            @Param("createdAt") OffsetDateTime createdAt,
            @Param("updatedAt") OffsetDateTime updatedAt,
            @Param("version") int version);

    int applyBalanceChange(
            @Param("id") String id,
            @Param("availableDelta") BigDecimal availableDelta,
            @Param("pendingDelta") BigDecimal pendingDelta,
            @Param("expectedVersion") int expectedVersion,
            @Param("newVersion") int newVersion,
            @Param("updatedAt") OffsetDateTime updatedAt);
}
