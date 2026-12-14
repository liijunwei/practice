-- Example movies, adapted from the Go project's seed data.
INSERT INTO movies (title, year, runtime, genres) VALUES
    ('fun movie1', 1992, 123, ARRAY['t1', 't2']),
    ('fun movie2', 2003, 10, ARRAY['t2', 't4']),
    ('fun movie3', 2018, 209, ARRAY['t1', 't2']),
    ('boring movie1', 2019, 49, ARRAY['t7', 't9']),
    ('boring movie2', 1992, 20, ARRAY['t11', 't29']);
