const anime = { id: "paper-moon", title: "Paper Moon Observatory", format: "TV", episode_count: 1 };

function initialize() {}
function search(query) {
  return anime.title.toLowerCase().includes(query.trim().toLowerCase()) ? [anime] : [];
}
function details(id) {
  if (id !== anime.id) throw new Error("Unknown title");
  return anime;
}
function episodes(query) {
  details(query.anime_id);
  return [{ id: "pilot", number: 1, title: "The First Signal" }];
}
function resolve(query, episode) {
  details(query.anime_id);
  if (episode !== "pilot") throw new Error("Unknown episode");
  return { type: "external-url", target: "https://example.com/" };
}
function health() { return true; }
