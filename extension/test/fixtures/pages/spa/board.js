// The synthetic single-page job board: "?job=1" shows a listing, no parameter shows the list.
// Navigation uses history.pushState, like the big job sites do.
(function () {
  const app = document.getElementById('app');

  function listView() {
    app.innerHTML = '<main><h1>Open positions</h1><ul><li><a href="?job=1" id="open-job">Data Engineer</a></li></ul></main>';
    document.getElementById('open-job').addEventListener('click', function (event) {
      event.preventDefault();
      history.pushState({}, '', '?job=1');
      render();
    });
  }

  function jobView() {
    app.innerHTML =
      '<main><a href="./board.html" id="back">Back to the list</a>' +
      '<h1>Data Engineer</h1><p class="company-name">Pinecrest Data</p>' +
      '<h2>Responsibilities</h2><ul><li>Build pipelines for station readings.</li><li>Keep data quality high.</li></ul>' +
      '<h2>Requirements</h2><ul><li>SQL and Python.</li><li>Experience with batch jobs.</li></ul>' +
      '<h2>What we offer</h2><ul><li>A quiet office.</li></ul>' +
      '<a href="#apply">Apply now</a></main>';
    document.getElementById('back').addEventListener('click', function (event) {
      event.preventDefault();
      history.pushState({}, '', './board.html');
      render();
    });
  }

  function render() {
    if (new URLSearchParams(location.search).get('job') === '1') jobView();
    else listView();
  }

  addEventListener('popstate', render);
  render();
})();
