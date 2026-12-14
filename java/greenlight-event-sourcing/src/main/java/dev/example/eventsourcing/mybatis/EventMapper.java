package dev.example.eventsourcing.mybatis;

import org.apache.ibatis.annotations.Mapper;
import org.apache.ibatis.annotations.Param;

import java.time.OffsetDateTime;
import java.util.List;

@Mapper
public interface EventMapper {

    List<EventRow> findByAggregateId(
            @Param("aggregateId") String aggregateId,
            @Param("fromVersion") int fromVersion);

    int selectCurrentVersion(@Param("aggregateId") String aggregateId);

    int insert(
            @Param("aggregateType") String aggregateType,
            @Param("aggregateId") String aggregateId,
            @Param("version") int version,
            @Param("parentId") String parentId,
            @Param("eventType") String eventType,
            @Param("payload") String payload,
            @Param("createdAt") OffsetDateTime createdAt);
}
