// Illustrative SDK entry point. Run 01 validates and stores this file.
const anime = { id: "paper-moon", title: "Paper Moon Observatory", format: "TV" };

function search(query) {
  return anime.title.toLowerCase().includes(query.trim().toLowerCase()) ? [anime] : [];
}

function details(id) {
  return id === anime.id ? anime : null;
}
