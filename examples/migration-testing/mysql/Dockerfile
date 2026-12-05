# Copyright 2026 Greenmask Inc.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# MySQL with the Sakila sample database (New BSD license), loaded on the first start of an empty volume.
FROM alpine:3.22 AS sakila
# The archive is rebuilt upstream now and then; the two SQL files are what is pinned.
RUN wget -q -O /tmp/sakila-db.tar.gz https://downloads.mysql.com/docs/sakila-db.tar.gz \
 && tar -xzf /tmp/sakila-db.tar.gz -C /tmp \
 && cd /tmp/sakila-db \
 && echo "b32170e1e2ad5828749b61a5ec896155bcd143104b076e5ee8a3a3b013f44915  sakila-schema.sql" | sha256sum -c - \
 && echo "8c228c678cec6ea9e5145ea868f48be87982252e806a547dcddb67758cadf174  sakila-data.sql" | sha256sum -c -

FROM mysql:8.4
# Run in name order: the schema, then the data.
COPY --from=sakila /tmp/sakila-db/sakila-schema.sql /docker-entrypoint-initdb.d/1-schema.sql
COPY --from=sakila /tmp/sakila-db/sakila-data.sql /docker-entrypoint-initdb.d/2-data.sql
