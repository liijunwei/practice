package dev.example.greenlight.movies;

public record PageMetadata(
        int currentPage,
        int pageSize,
        int firstPage,
        int lastPage,
        long totalRecords) {

    public static PageMetadata empty() {
        return new PageMetadata(0, 0, 0, 0, 0);
    }

    public static PageMetadata of(long totalRecords, int page, int pageSize) {
        if (totalRecords == 0) {
            return empty();
        }
        int lastPage = (int) ((totalRecords + pageSize - 1) / pageSize);
        return new PageMetadata(page, pageSize, 1, lastPage, totalRecords);
    }
}
