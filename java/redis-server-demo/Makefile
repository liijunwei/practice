.PHONY: test package run clean ping connect set

test:
	./gradlew test

package:
	./gradlew build

run:
	./gradlew run

ping:
	redis-cli -p 6378 ping

connect:
	redis-cli -p 6378

set:
	redis-cli -p 6378 SET admin ahmed

clean:
	./gradlew clean
